package waha

import "strings"

type MeInfo struct {
	ID       string `json:"id"`
	PushName string `json:"pushName"`
}

type SessionInfo struct {
	Name   string  `json:"name"`
	Status string  `json:"status"` // STOPPED|STARTING|SCAN_QR_CODE|WORKING|FAILED
	Me     *MeInfo `json:"me,omitempty"`
}

// createSessionReq is the body for POST /api/sessions.
type createSessionReq struct {
	Name string `json:"name"`
}

type SendTextReq struct {
	ChatID  string `json:"chatId"`
	Text    string `json:"text"`
	Session string `json:"session"`
}

// sendFile is WAHA's inline file payload: base64 bytes plus the metadata it
// needs to present them. Used instead of a URL so the gateway never has to be
// publicly reachable for WAHA to fetch from.
type sendFile struct {
	MimeType string `json:"mimetype"`
	FileName string `json:"filename"`
	Data     string `json:"data"` // base64, no data: prefix
}

// SendImageReq is the body for POST /api/sendImage.
type SendImageReq struct {
	ChatID  string   `json:"chatId"`
	File    sendFile `json:"file"`
	Caption string   `json:"caption"`
	Session string   `json:"session"`
}

// SendResult tolerates both WEBJS/WPP (id._serialized) and NOWEB/GOWS (key.id)
// response shapes — WAHA does not normalize this across engines.
type SendResult struct {
	ID struct {
		Serialized string `json:"_serialized"`
	} `json:"id"`
	Key struct {
		ID string `json:"id"`
	} `json:"key"`
}

func (r *SendResult) MessageID() string {
	if r == nil {
		return ""
	}
	if r.ID.Serialized != "" {
		return r.ID.Serialized
	}
	return r.Key.ID
}

// PhoneToChatID normalizes an Indonesian number and appends WAHA's DM suffix.
func PhoneToChatID(phone string) string {
	return NormalizePhone(phone) + "@c.us"
}

// NormalizePhone mirrors handlers.normalizeWhatsApp (kept here to avoid an
// import cycle — waha must not import handlers).
//
// Digits only, and the "00" international prefix goes before the local-zero
// rule, exactly as there. Stripping just spaces, hyphens and "+" turned
// "(0812) 3456-7890" into "62(0812)…" and "0062812…" into "6262812…", so a
// number typed into the manual opt-out form was stored in a form no message
// ever matched.
func NormalizePhone(phone string) string {
	var digits strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	d := strings.TrimPrefix(digits.String(), "00")
	switch {
	case strings.HasPrefix(d, "62"):
	case strings.HasPrefix(d, "0"):
		d = "62" + d[1:]
	default:
		d = "62" + d
	}
	// "+62 0812…": drop the trunk zero, as handlers.normalizeWhatsApp does.
	if strings.HasPrefix(d, "620") {
		d = "62" + d[3:]
	}
	return d
}
