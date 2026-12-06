package handlers

// The outbound queue and its worker.
//
// Every message written by SendAndLog lands here as a "queued" row and leaves
// only when the rate policy allows it. That indirection exists for one reason:
// WAHA drives an unofficial WhatsApp client, and the account gets banned for
// looking automated — bursts, metronome-perfect spacing, messaging at 03:00.
// None of that can be prevented at the call sites, because the dispatcher
// fires on a clock and a closing lesson sends three messages at once.
//
// The decision logic is in wasendrules.go and unit-tested. This file only
// counts, sleeps and sends.

import (
	"context"
	"encoding/base64"
	"errors"
	"log"
	"math/rand"
	"sync"
	"sync/atomic"
	"time"

	"handayani-core/database"
	"handayani-core/models"
	"handayani-core/observability"
	"handayani-core/waha"

	"gorm.io/gorm"
)

// Statuses this file owns, beyond the delivery ones WAHA reports.
const (
	statusQueued  = "queued"
	statusBlocked = "blocked"
	statusSent    = "sent"
	statusFailed  = "failed"
)

// maxSendAttempts bounds retries of a failing send.
//
// Retrying at all is deliberate: WAHA gets restarted, and before the queue a
// session-close notification caught mid-restart was simply lost. Bounding it
// is equally deliberate — a permanently bad recipient must not be retried
// forever, because to WhatsApp that is indistinguishable from probing.
const maxSendAttempts = 3

// Worker pacing. idleWait is a fallback only: an enqueue signals the worker
// directly, so a queued message is not waiting on this.
const (
	idleWait   = 30 * time.Second
	minWait    = time.Second
	maxWait    = 5 * time.Minute
	drainBatch = 25
	afterSend  = time.Second
)

// sendSignal wakes the worker when something is enqueued or the policy changes.
// Capacity 1 with a non-blocking send: coalescing wake-ups is correct, since
// the worker re-reads the whole queue on every pass.
var sendSignal = make(chan struct{}, 1)

// signalSender nudges the worker without ever blocking the caller. A send must
// not be able to stall a lesson closing.
func signalSender() {
	select {
	case sendSignal <- struct{}{}:
	default:
	}
}

// lastAttemptAt is when WAHA was last CALLED, in unix nanoseconds, successful
// or not.
//
// The DB's sent_at cannot serve this. A failed send stamps nothing, so pacing
// on sent_at alone left the failure path completely unthrottled: enqueueing
// five messages while WAHA was unreachable fired five HTTP calls inside one
// second, because each enqueue's signal short-circuits the post-send wait.
// That is the burst behaviour the queue exists to prevent, and a failed call
// still reaches WhatsApp's infrastructure through WAHA.
//
// In memory rather than in the DB because it only has to survive between
// passes of one goroutine; sent_at covers pacing across a restart.
var lastAttemptAt atomic.Int64

func lastAttempt() time.Time {
	ns := lastAttemptAt.Load()
	if ns == 0 {
		return time.Time{}
	}
	return time.Unix(0, ns)
}

// ==================== POLICY ====================

// defaultSendPolicy is what an unconfigured install runs at.
//
// Timid on purpose. An 8-15s gap works out around 4-7 messages a minute, and
// 300/day is well under what a warmed-up number tolerates but far more than a
// driving school in Kendari actually sends. Being too slow costs a late
// message; being too fast costs the number.
func defaultSendPolicy() models.WhatsAppSendPolicy {
	return models.WhatsAppSendPolicy{
		ID:                  models.WhatsAppSendPolicyRowID,
		Paused:              false,
		MaxPerMinute:        4,
		MaxPerHour:          60,
		MaxPerDay:           300,
		MinGapSeconds:       8,
		JitterSeconds:       7,
		MaxPerContactPerDay: 6,
		QuietHoursEnabled:   true,
		QuietStartMinutes:   21 * 60,
		QuietEndMinutes:     7 * 60,
	}
}

// loadSendPolicy reads the single policy row, falling back to the defaults.
//
// Not cached: it is one indexed row read at most once a second by the worker,
// and a cache would mean a manager's "Pause" needed a restart to take effect —
// exactly when they are least able to wait for one.
//
// A failed read also falls back to the defaults here, which suits only a
// display (the send-paused gauge). Anything that acts on the policy uses
// readSendPolicy: the defaults are unpaused, so the worker would send during a
// manager's pause, and a save built on them would reset every tuned limit.
func loadSendPolicy() models.WhatsAppSendPolicy {
	p, err := readSendPolicy()
	if err != nil {
		return defaultSendPolicy()
	}
	return p
}

// readSendPolicy is loadSendPolicy that tells a failed read apart from no
// row. No row is the defaults; a failed read is an error.
func readSendPolicy() (models.WhatsAppSendPolicy, error) {
	var p models.WhatsAppSendPolicy
	if err := database.DB.First(&p, models.WhatsAppSendPolicyRowID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return defaultSendPolicy(), nil
		}
		return models.WhatsAppSendPolicy{}, err
	}
	// A row written before a field existed would read as 0, which
	// evaluateSendPolicy treats as "no limit". Fall back per field so a
	// half-populated row cannot silently remove a cap.
	d := defaultSendPolicy()
	if p.MaxPerMinute <= 0 {
		p.MaxPerMinute = d.MaxPerMinute
	}
	if p.MaxPerHour <= 0 {
		p.MaxPerHour = d.MaxPerHour
	}
	if p.MaxPerDay <= 0 {
		p.MaxPerDay = d.MaxPerDay
	}
	if p.MaxPerContactPerDay <= 0 {
		p.MaxPerContactPerDay = d.MaxPerContactPerDay
	}
	return p, nil
}

// jitteredGap is the spacing to enforce since the previous send.
//
// The randomness is not decoration: identical intervals are a stronger
// automation fingerprint than the volume, so the gap is deliberately uneven.
func jitteredGap(p models.WhatsAppSendPolicy) time.Duration {
	gap := time.Duration(p.MinGapSeconds) * time.Second
	if p.JitterSeconds > 0 {
		gap += time.Duration(rand.Intn(p.JitterSeconds+1)) * time.Second
	}
	return gap
}

// ==================== COUNTING ====================

// sentStatuses are the rows that count against a rate window: anything WAHA
// accepted. A failed row never reached WhatsApp, and a queued one has not left.
var sentStatuses = []string{statusSent, "delivered", "read"}

// globalSendWindow counts what has actually gone out over each window.
//
// Counts on sent_at, not created_at: with a queue those differ, and counting
// enqueue times would let a backlog written in one second burst out at that
// same rate — measuring the wrong clock in the one place it matters.
//
// A failed count is returned, never read as zero: zero means "nothing sent",
// which lifts every cap — the ban protection failing open exactly while the
// database is in trouble.
func globalSendWindow(now time.Time) (sendWindow, error) {
	var w sendWindow

	count := func(since time.Time) (int, error) {
		var n int64
		err := database.DB.Model(&models.WhatsAppMessageLog{}).
			Where("direction = ? AND status IN ? AND sent_at >= ?", "outbound", sentStatuses, since).
			Count(&n).Error
		return int(n), err
	}
	var err error
	if w.Minute, err = count(now.Add(-time.Minute)); err != nil {
		return w, err
	}
	if w.Hour, err = count(now.Add(-time.Hour)); err != nil {
		return w, err
	}
	if w.Day, err = count(startOfDay(now)); err != nil {
		return w, err
	}

	// Limit(1).Find, not First: an empty table is the normal state on a fresh
	// install, and First logs it as ErrRecordNotFound on every single pass.
	var last []models.WhatsAppMessageLog
	if err := database.DB.Select("sent_at").
		Where("direction = ? AND sent_at IS NOT NULL", "outbound").
		Order("sent_at DESC").Limit(1).Find(&last).Error; err != nil {
		// Unknown is not "never": a zero LastSentAt skips the pacing gap.
		return w, err
	}
	if len(last) == 1 && last[0].SentAt != nil {
		w.LastSentAt = *last[0].SentAt
	}
	return w, nil
}

// contactSendCountToday counts today's messages to one chat.
func contactSendCountToday(chatID string, now time.Time) (int, error) {
	var n int64
	err := database.DB.Model(&models.WhatsAppMessageLog{}).
		Where("direction = ? AND chat_id = ? AND status IN ? AND sent_at >= ?",
			"outbound", chatID, sentStatuses, startOfDay(now)).
		Count(&n).Error
	return int(n), err
}

// ==================== WORKER ====================

// StartBackgroundWorkers starts the notification dispatcher and the queue
// drainer, and returns a channel that is closed once both have stopped after
// ctx ends.
//
// They must stop before the worker lock is handed on (database.StartWorkers).
// They used to run until the process exited, while the lock was released the
// moment shutdown began, so for the whole request drain the next pod ran its
// own pair alongside, and two drainers each keeping the per-send gap double
// the send rate. (The dispatcher's sends are claimed in the database, so a
// second dispatcher repeats nothing; it is stopped too, for the same rule.)
func StartBackgroundWorkers(ctx context.Context) <-chan struct{} {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		runNotificationDispatcher(ctx)
	}()
	go func() {
		defer wg.Done()
		runWhatsAppSender(ctx)
	}()
	stopped := make(chan struct{})
	go func() {
		wg.Wait()
		close(stopped)
	}()
	return stopped
}

// runWhatsAppSender is the queue drainer, until ctx ends.
//
// One goroutine, so the per-send spacing is a property of the system rather
// than of each caller: two concurrent senders would each honour the gap and
// still double the rate.
func runWhatsAppSender(ctx context.Context) {
	for ctx.Err() == nil {
		senderStepCtx(ctx, time.Now(), time.After)
	}
}

// senderStep is one turn of the worker: a drain pass, then a wait for either a
// wake-up signal or the pass's own deadline. Split out of the loop so a test can
// drive single turns with a fake clock instead of starting the goroutine.
func senderStep(now time.Time, after func(time.Duration) <-chan time.Time) {
	senderStepCtx(context.Background(), now, after)
}

// senderStepCtx is senderStep that also returns as soon as ctx ends.
func senderStepCtx(ctx context.Context, now time.Time, after func(time.Duration) <-chan time.Time) {
	wait := drainOnce(now)
	select {
	case <-ctx.Done():
	case <-sendSignal:
	case <-after(wait):
	}
}

// drainOnce makes one pass and returns how long to wait before the next.
//
// At most one message leaves per pass. The alternative — looping until the
// budget runs out — would have to re-derive the gap after every send anyway,
// and getting that wrong is what produces a burst.
func drainOnce(now time.Time) (wait time.Duration) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[wa-queue] recovered: %v", r)
			wait = idleWait
		}
	}()

	p, err := readSendPolicy()
	if err != nil {
		// Hold everything: the pause and the quiet hours live in this row.
		log.Printf("[wa-queue] reading the send policy: %v", err)
		return idleWait
	}
	gap := jitteredGap(p)

	// Pace ATTEMPTS, before looking at the queue at all. Without this an
	// enqueue signal wakes the worker and skips the wait it was serving,
	// which is harmless for a successful send (the sent_at gap check catches
	// it) but let a run of failures out as a burst.
	if last := lastAttempt(); !last.IsZero() && gap > 0 {
		if next := last.Add(gap); next.After(now) {
			return clampWait(next.Sub(now))
		}
	}

	var rows []models.WhatsAppMessageLog
	if err := database.DB.
		Where("direction = ? AND status = ? AND (scheduled_at IS NULL OR scheduled_at <= ?)",
			"outbound", statusQueued, now).
		Order("scheduled_at ASC, id ASC").Limit(drainBatch).Find(&rows).Error; err != nil {
		return idleWait
	}
	if len(rows) == 0 {
		return idleWait
	}

	w, err := globalSendWindow(now)
	if err != nil {
		log.Printf("[wa-queue] counting recent sends: %v", err)
		return idleWait
	}

	for i := range rows {
		rec := rows[i]
		// Re-checked at send time, not only at enqueue: a message can sit in
		// the queue for hours (quiet hours, a retry backoff, a per-contact
		// cap), and someone who replies STOP in that window must not still
		// receive it the next morning.
		if honoursOptOut(rec.Context) {
			out, err := readOptOut(rec.ChatID)
			if err != nil {
				// Not knowing is not consent: hold the pass rather than send.
				log.Printf("[wa-queue] reading the opt-out list: %v", err)
				return idleWait
			}
			if out {
				markBlocked(&rec)
				continue
			}
		}
		if w.ContactDay, err = contactSendCountToday(rec.ChatID, now); err != nil {
			log.Printf("[wa-queue] counting today's sends to one contact: %v", err)
			return idleWait
		}

		v := evaluateSendPolicy(p, w, now, gap)
		switch {
		case v.Send:
			sendQueued(&rec)
			return afterSend
		case v.Scope == deferMessage:
			// Only this row waits. Skipping to the next one is what stops a
			// single over-messaged contact from stalling everyone behind them.
			deferMessageRow(&rec, v)
			continue
		default:
			return clampWait(v.RetryAt.Sub(now))
		}
	}
	// Every candidate was individually deferred.
	return idleWait
}

// clampWait keeps a computed sleep sane: never a busy-loop, never so long that
// a policy change or a rolled-over counter goes unnoticed.
func clampWait(d time.Duration) time.Duration {
	if d < minWait {
		return minWait
	}
	if d > maxWait {
		return maxWait
	}
	return d
}

// markBlocked takes a queued row out of the queue because its recipient opted
// out after it was written. Same end state enqueue gives a message blocked up
// front, so the log reads the same either way.
func markBlocked(rec *models.WhatsAppMessageLog) {
	detail := truncateErrorDetail(ErrOptedOut.Error())
	database.DB.Model(rec).Updates(map[string]interface{}{
		"status":        statusBlocked,
		"error_detail":  &detail,
		"media_payload": nil,
	})
	rec.Status, rec.ErrorDetail, rec.MediaPayload = statusBlocked, &detail, nil
	observability.WhatsAppMessage(rec.Context, statusBlocked)
	publishWAMessage(*rec)
}

// deferMessageRow pushes one message's schedule forward and records why.
func deferMessageRow(rec *models.WhatsAppMessageLog, v sendVerdict) {
	at := v.RetryAt
	reason := truncateErrorDetail("ditahan: " + v.Reason)
	database.DB.Model(rec).Updates(map[string]interface{}{
		"scheduled_at": &at,
		"error_detail": &reason,
	})
	rec.ScheduledAt, rec.ErrorDetail = &at, &reason
	publishWAMessage(*rec)
}

// sendQueued performs the actual WAHA call for one queued row.
func sendQueued(rec *models.WhatsAppMessageLog) {
	// Stamped before the call, not after: what has to be spaced is the moment
	// WAHA is contacted, and stamping afterwards would let a 30-second timeout
	// count as zero elapsed time.
	lastAttemptAt.Store(time.Now().UnixNano())

	client := WA()
	if client == nil {
		retryOrFail(rec, ErrWANotConfigured)
		return
	}

	var (
		wahaID string
		err    error
	)
	if rec.MessageType == "image" && rec.MediaPayload != nil {
		// The caption is the row's Content, exactly as SendImageAndLog stored
		// it — the image travels as base64 on the row so a queued QR survives
		// a restart without having to be regenerated.
		var data []byte
		if data, err = base64.StdEncoding.DecodeString(*rec.MediaPayload); err == nil {
			var res *waha.SendResult
			if res, err = client.SendImage(rec.ChatID, rec.Content,
				rec.MediaFilename, rec.MediaMimeType, data); err == nil {
				wahaID = res.MessageID()
			}
		}
	} else {
		var res *waha.SendResult
		if res, err = client.SendText(rec.ChatID, rec.Content); err == nil {
			wahaID = res.MessageID()
		}
	}

	if err != nil {
		retryOrFail(rec, err)
		return
	}
	markQueuedSent(rec, wahaID)
}

// retryOrFail keeps a message in the queue for another attempt, or gives up.
//
// Backoff grows with the attempt so a WAHA that is down is not hammered — that
// traffic is itself part of what gets a session flagged.
func retryOrFail(rec *models.WhatsAppMessageLog, err error) {
	rec.Attempts++
	if rec.Attempts >= maxSendAttempts {
		database.DB.Model(rec).Update("attempts", rec.Attempts)
		markFailed(rec, err)
		return
	}
	at := time.Now().Add(time.Duration(rec.Attempts) * 2 * time.Minute)
	detail := truncateErrorDetail(err.Error())
	database.DB.Model(rec).Updates(map[string]interface{}{
		"attempts":     rec.Attempts,
		"scheduled_at": &at,
		"error_detail": &detail,
	})
	rec.ScheduledAt, rec.ErrorDetail = &at, &detail
	publishWAMessage(*rec)
	log.Printf("[wa-queue] message %d attempt %d failed, retrying at %s: %v",
		rec.ID, rec.Attempts, at.Format(time.RFC3339), err)
}

// markQueuedSent stamps sent_at, which is what every rate window counts on,
// and drops the media payload now that it has served its purpose.
func markQueuedSent(rec *models.WhatsAppMessageLog, wahaID string) {
	now := time.Now()
	updates := map[string]interface{}{
		"status":        statusSent,
		"sent_at":       &now,
		"error_detail":  nil,
		"media_payload": nil,
	}
	rec.Status, rec.SentAt, rec.ErrorDetail, rec.MediaPayload = statusSent, &now, nil, nil
	if wahaID != "" {
		updates["waha_message_id"] = &wahaID
		rec.WahaMessageID = &wahaID
	}
	database.DB.Model(rec).Updates(updates)
	observability.WhatsAppMessage(rec.Context, statusSent)
	publishWAMessage(*rec)
}
