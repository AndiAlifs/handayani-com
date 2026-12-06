package handlers

import (
	"context"
	"testing"
	"time"

	"handayani-core/models"
	"handayani-core/whatsapp"
)

// A "stop" typed in a group is not that member asking us to stop: it used to
// store the group's id as an opt-out and post the unsubscribe confirmation to
// the whole group. Status posts and channels went to the assistant, whose
// guard knew only "@g.us".
func TestPass17KeywordsAndAssistantOnlyAnswerDirectChats(t *testing.T) {
	db := msgWebhookDB(t)
	db.Create(&models.AIConfig{ID: models.AIConfigRowID, ChatEnabled: true})
	dispatched := make(chan whatsapp.MessagePayload, 4)
	prev := chatbotDispatch
	chatbotDispatch = func(_ context.Context, p whatsapp.MessagePayload) { dispatched <- p }
	t.Cleanup(func() { chatbotDispatch = prev })

	msgDeliver(t, "message", "default", map[string]any{"id": "G1", "from": "120363012345678901@g.us", "body": "stop"})
	msgDeliver(t, "message", "default", map[string]any{"id": "B1", "from": "status@broadcast", "body": "Promo hari ini"})
	msgDeliver(t, "message", "default", map[string]any{"id": "N1", "from": "120363098765432109@newsletter", "body": "berapa harganya?"})

	var optOuts int64
	db.Model(&models.WhatsAppOptOut{}).Count(&optOuts)
	if optOuts != 0 {
		t.Fatalf("a group message was stored as an opt-out (%d rows)", optOuts)
	}
	select {
	case p := <-dispatched:
		t.Fatalf("a non-direct chat reached the assistant: %+v", p)
	case <-time.After(200 * time.Millisecond):
	}
	var outbound int64
	db.Model(&models.WhatsAppMessageLog{}).Where("direction = ?", "outbound").Count(&outbound)
	if outbound != 0 {
		t.Fatalf("something was sent back to a group or broadcast (%d rows)", outbound)
	}
	var inbound int64
	db.Model(&models.WhatsAppMessageLog{}).Where("direction = ?", "inbound").Count(&inbound)
	if inbound != 3 {
		t.Fatalf("inbound rows = %d, want all 3 still logged", inbound)
	}

	// A direct chat is still answered.
	msgDeliver(t, "message", "default", map[string]any{"id": "D1", "from": "6281200009@c.us", "body": "halo"})
	select {
	case <-dispatched:
	case <-time.After(2 * time.Second):
		t.Fatal("a direct message did not reach the assistant")
	}
}

// A STOP from an "@lid" sender has no phone number to put on the list. It
// used to store a blank number, which suppresses nothing, and tell the
// sender they were unsubscribed.
func TestPass17StopFromASenderWithNoNumberIsNotFakedAsDone(t *testing.T) {
	db := msgWebhookDB(t)
	events := msgSubscribe(t)
	msgDeliver(t, "message", "default", map[string]any{"id": "L1", "from": "123456789012345@lid", "body": "STOP"})

	rows := msgWaitOutbound(t, db, events)
	if rows[0].Content != keywordUnresolvedText {
		t.Fatalf("reply = %q, want the could-not-apply text", rows[0].Content)
	}
	var optOuts int64
	db.Model(&models.WhatsAppOptOut{}).Count(&optOuts)
	if optOuts != 0 {
		t.Fatalf("a blank opt-out was stored (%d rows)", optOuts)
	}
	if _, err := recordOptOut("123456789012345@lid", "keyword", "STOP"); err == nil {
		t.Fatal("recordOptOut accepted a sender with no phone number")
	}
}

func TestPass17IsDirectChat(t *testing.T) {
	for id, want := range map[string]bool{
		"6281200001@c.us":               true,
		"123456789012345@lid":           true,
		"6281200001":                    true,
		"120363012345678901@g.us":       false,
		"status@broadcast":              false,
		"120363098765432109@newsletter": false,
		"120363098765432109@NEWSLETTER": false,
	} {
		if got := isDirectChat(id); got != want {
			t.Errorf("isDirectChat(%q) = %v, want %v", id, got, want)
		}
	}
}
