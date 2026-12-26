package account

import (
	"encoding/json"
	"log/slog"
	"net/url"
	"strings"
)

type ProfileBadge struct {
	ID    string            `json:"id"`
	Name  string            `json:"name"`
	Names map[string]string `json:"names,omitempty"`
	URL   string            `json:"url"`
}

type BadgeDetails []ProfileBadge

// Apply the same checks to live profiles and the persisted account snapshot.
// A bad decoration must not prevent login or hide other valid badges.
func (d *BadgeDetails) UnmarshalJSON(data []byte) error {
	*d = nil
	var items []json.RawMessage
	if err := json.Unmarshal(data, &items); err != nil {
		slog.Warn("drop malformed badge list", "error", err)
		return nil
	}
	for _, item := range items {
		var b ProfileBadge
		if err := json.Unmarshal(item, &b); err != nil {
			slog.Warn("drop malformed profile badge", "error", err)
			continue
		}
		u, err := url.Parse(b.URL)
		if err != nil || u.Hostname() == "" || u.User != nil || checkURLScheme(u) != nil || strings.TrimSpace(b.ID) == "" || strings.TrimSpace(b.Name) == "" {
			slog.Warn("drop invalid profile badge")
			continue
		}
		*d = append(*d, b)
	}
	return nil
}
