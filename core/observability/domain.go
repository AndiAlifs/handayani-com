package observability

import (
	"strings"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
)

var (
	whatsappMessagesTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "handayani_whatsapp_messages_total",
			Help: "Total outbound WhatsApp messages by context and lifecycle status.",
		},
		[]string{"context", "status"},
	)

	wahaSessionStatus = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "handayani_waha_session_status",
			Help: "Current WAHA session state (1 for active state, 0 otherwise).",
		},
		[]string{"status"},
	)

	chatbotRepliesTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "handayani_chatbot_replies_total",
			Help: "Total inbound WhatsApp chatbot handling outcomes.",
		},
		[]string{"outcome"},
	)

	aiProxyErrorsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "handayani_ai_proxy_errors_total",
			Help: "Total upstream errors returned by the gateway AI reverse proxy.",
		},
		[]string{"route"},
	)

	wahaStatusMu   sync.Mutex
	wahaSeenStates = map[string]struct{}{
		"WORKING":      {},
		"STARTING":     {},
		"SCAN_QR_CODE": {},
		"STOPPED":      {},
		"FAILED":       {},
	}

	queueDepthOnce sync.Once
	queueDepthMu   sync.RWMutex
	queueDepthFn   = func() float64 { return 0 }

	sendPausedOnce sync.Once
	sendPausedMu   sync.RWMutex
	sendPausedFn   = func() float64 { return 0 }
)

func init() {
	Registry.MustRegister(
		whatsappMessagesTotal,
		wahaSessionStatus,
		chatbotRepliesTotal,
		aiProxyErrorsTotal,
	)
	for st := range wahaSeenStates {
		wahaSessionStatus.WithLabelValues(st).Set(0)
	}
}

// WhatsAppMessage increments handayani_whatsapp_messages_total{context,status}.
func WhatsAppMessage(contextLabel, status string) {
	if contextLabel == "" {
		contextLabel = "unknown"
	}
	if status == "" {
		status = "unknown"
	}
	whatsappMessagesTotal.WithLabelValues(contextLabel, status).Inc()
}

// SetWAHAStatus marks status as 1 and zeroes every other known/seen WAHA state.
func SetWAHAStatus(status string) {
	st := strings.TrimSpace(status)
	if st == "" {
		return
	}
	wahaStatusMu.Lock()
	defer wahaStatusMu.Unlock()
	wahaSeenStates[st] = struct{}{}
	for known := range wahaSeenStates {
		if known == st {
			wahaSessionStatus.WithLabelValues(known).Set(1)
		} else {
			wahaSessionStatus.WithLabelValues(known).Set(0)
		}
	}
}

// ChatbotReply increments handayani_chatbot_replies_total{outcome}.
func ChatbotReply(outcome string) {
	if outcome == "" {
		outcome = "unknown"
	}
	chatbotRepliesTotal.WithLabelValues(outcome).Inc()
}

// AIProxyError increments handayani_ai_proxy_errors_total{route}.
func AIProxyError(route string) {
	if route == "" {
		route = "unknown"
	}
	aiProxyErrorsTotal.WithLabelValues(route).Inc()
}

// Prometheus computes increase() from the difference between two samples, so
// a counter series that first appears already at 1 contributes nothing: the
// first event after every restart would be lost from the dashboards. The Prime
// functions create the known label sets at zero up front. The label values
// live with their callers in handlers and main, which this package cannot
// import, so they pass them in.

// PrimeWhatsAppMessages creates handayani_whatsapp_messages_total at zero for
// every context × status pair.
func PrimeWhatsAppMessages(contexts, statuses []string) {
	for _, c := range contexts {
		for _, s := range statuses {
			whatsappMessagesTotal.WithLabelValues(c, s)
		}
	}
}

// PrimeChatbotReplies creates handayani_chatbot_replies_total at zero for each outcome.
func PrimeChatbotReplies(outcomes ...string) {
	for _, o := range outcomes {
		chatbotRepliesTotal.WithLabelValues(o)
	}
}

// PrimeAIProxyErrors creates handayani_ai_proxy_errors_total at zero for each route template.
func PrimeAIProxyErrors(routes ...string) {
	for _, r := range routes {
		aiProxyErrorsTotal.WithLabelValues(r)
	}
}

// RegisterQueueDepth registers handayani_whatsapp_queue_depth once against Registry.
// Subsequent calls swap the underlying callback cleanly (safe for tests).
func RegisterQueueDepth(fn func() float64) {
	if fn == nil {
		return
	}
	queueDepthMu.Lock()
	queueDepthFn = fn
	queueDepthMu.Unlock()

	queueDepthOnce.Do(func() {
		Registry.MustRegister(prometheus.NewGaugeFunc(
			prometheus.GaugeOpts{
				Name: "handayani_whatsapp_queue_depth",
				Help: "Number of outbound WhatsApp messages currently queued for delivery.",
			},
			func() float64 {
				queueDepthMu.RLock()
				cb := queueDepthFn
				queueDepthMu.RUnlock()
				return cb()
			},
		))
	})
}

// RegisterSendPaused registers handayani_whatsapp_send_paused once against Registry
// (1 when outbound sending is manually paused or inside active quiet hours, else 0).
func RegisterSendPaused(fn func() float64) {
	if fn == nil {
		return
	}
	sendPausedMu.Lock()
	sendPausedFn = fn
	sendPausedMu.Unlock()

	sendPausedOnce.Do(func() {
		Registry.MustRegister(prometheus.NewGaugeFunc(
			prometheus.GaugeOpts{
				Name: "handayani_whatsapp_send_paused",
				Help: "1 when WhatsApp outbound delivery is paused or inside quiet hours, 0 otherwise.",
			},
			func() float64 {
				sendPausedMu.RLock()
				cb := sendPausedFn
				sendPausedMu.RUnlock()
				return cb()
			},
		))
	})
}
