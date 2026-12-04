package owner

import (
	"crypto/rand"
	"errors"
	"skalet.app/skalet/internal/files"
	"slices"
	"time"
)

// A browser installation can have a new storage container. Its manifest carries one half of a one-use transfer;
// the other is an HttpOnly cookie copied during installation. Neither part authorizes an API call on its own.
type installation struct {
	Key   string    `json:"key"`
	Until time.Time `json:"until"`
}

func (b *Browsers) PrepareInstall(selector, cookie string) (string, string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	next := b.record
	next.Installs = slices.DeleteFunc(slices.Clone(next.Installs), func(i installation) bool { return !i.Until.After(now) })
	if len(cookie) == 0 || len(cookie) > 128 {
		cookie = rand.Text() + rand.Text()
	}
	if len(selector) > 0 && len(selector) <= 128 {
		key := HashOf(selector + "." + cookie)
		for _, v := range next.Installs {
			if v.Key == key {
				return selector, cookie, nil
			}
		}
	}
	selector = rand.Text() + rand.Text()
	next.Installs = append(next.Installs, installation{HashOf(selector + "." + cookie), now.Add(7 * 24 * time.Hour)})
	if len(next.Installs) > browserLimit {
		next.Installs = next.Installs[1:]
	}
	if err := files.WriteJSON(b.path, next); err != nil {
		return "", "", err
	}
	b.record = next
	return selector, cookie, nil
}
func (b *Browsers) InstallBrowser(selector, cookie string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(selector) < 32 || len(selector) > 128 || len(cookie) < 32 || len(cookie) > 128 {
		return "", errors.New("installation handoff unavailable")
	}
	key := HashOf(selector + "." + cookie)
	for i, v := range b.record.Installs {
		if v.Key == key && v.Until.After(time.Now()) {
			next := b.record
			next.Installs = slices.Delete(slices.Clone(next.Installs), i, i+1)
			if err := files.WriteJSON(b.path, next); err != nil {
				return "", err
			}
			b.record = next
			return b.addBrowser(), nil
		}
	}
	return "", errors.New("installation handoff expired or used")
}

// addBrowser gives a browser a grant, kept until Skalet stops. The caller holds b.mu.
func (b *Browsers) addBrowser() string {
	token := rand.Text() + rand.Text()
	b.browsers = append(b.browsers, HashOf(token))
	if len(b.browsers) > browserLimit {
		b.browsers = b.browsers[1:]
	}
	return token
}
