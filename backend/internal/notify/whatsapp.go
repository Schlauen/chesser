package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// WhatsApp sends messages through the WhatsApp Business Cloud API (Meta).
//
// Business-initiated messages must use a pre-approved message template. The
// template configured in WHATSAPP_TEMPLATE must have exactly one body
// parameter ({{1}}) which receives the message text.
type WhatsApp struct {
	Token, PhoneNumberID, Template, Lang, APIVersion string
	DefaultCountryCode                               string
	Client                                           *http.Client
}

func (w *WhatsApp) Enabled() bool {
	return w != nil && w.Token != "" && w.PhoneNumberID != "" && w.Template != ""
}

var spaces = regexp.MustCompile(`\s+`)

func (w *WhatsApp) Send(ctx context.Context, phone, text string) error {
	to, err := NormalizePhone(phone, w.DefaultCountryCode)
	if err != nil {
		return err
	}
	// Template parameters may not contain newlines, tabs or long runs of spaces.
	param := strings.TrimSpace(spaces.ReplaceAllString(text, " "))
	payload := map[string]any{
		"messaging_product": "whatsapp",
		"to":                to,
		"type":              "template",
		"template": map[string]any{
			"name":     w.Template,
			"language": map[string]string{"code": w.Lang},
			"components": []any{map[string]any{
				"type":       "body",
				"parameters": []any{map[string]string{"type": "text", "text": param}},
			}},
		},
	}
	body, _ := json.Marshal(payload)
	url := fmt.Sprintf("https://graph.facebook.com/%s/%s/messages", w.APIVersion, w.PhoneNumberID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+w.Token)
	req.Header.Set("Content-Type", "application/json")
	client := w.Client
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("whatsapp api: %s: %s", resp.Status, msg)
	}
	return nil
}

// NormalizePhone converts a phone number into the international digits-only
// format expected by WhatsApp, e.g. "079 123 45 67" -> "41791234567".
func NormalizePhone(phone, defaultCountry string) (string, error) {
	var digits strings.Builder
	trimmed := strings.TrimSpace(phone)
	for _, r := range trimmed {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	d := digits.String()
	switch {
	case strings.HasPrefix(trimmed, "+"):
	case strings.HasPrefix(d, "00"):
		d = d[2:]
	case strings.HasPrefix(d, "0"):
		d = defaultCountry + d[1:]
	}
	if len(d) < 8 || len(d) > 15 {
		return "", fmt.Errorf("invalid phone number %q", phone)
	}
	return d, nil
}
