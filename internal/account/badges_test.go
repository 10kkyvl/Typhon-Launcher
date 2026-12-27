package account

import (
	"encoding/json"
	"testing"
)

func TestBadgeDetailsSurviveCacheWithoutTrustingBrokenImages(t *testing.T) {
	const raw = `{"id":"u","badgeDetails":[null,42,
 {"id":"local","name":"Local","url":"file:///test.svg"},
 {"id":"plain","name":"Plain","url":"http://example.com/test.svg"},
 {"id":"js","name":"Script","url":"javascript:void(0)"},
 {"id":"credentials","name":"Basic","url":"https://u:p@example.com/a.svg"},
 {"id":"blank","name":" ","url":"https://example.com/b.svg"},
 {"id":"future","name":"Pioneer","names":{"ru":"Первый"},"url":"https://api.test/v1/profile-badges/hash.svg"}]}`
	var u CurrentUser
	if err := json.Unmarshal([]byte(raw), &u); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(cachedProfile{User: u})
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		User struct {
			ID           string
			BadgeDetails []struct {
				ID, Name, URL string
				Names         map[string]string
			}
		}
	}
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	got := result.User.BadgeDetails
	if result.User.ID != "u" || len(got) != 1 || got[0].ID != "future" || got[0].Name != "Pioneer" || got[0].Names["ru"] != "Первый" || got[0].URL != "https://api.test/v1/profile-badges/hash.svg" {
		t.Fatalf("cached profile: %+v", result.User)
	}
}
