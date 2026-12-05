package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func within(parent, child string) bool {
	rel, err := filepath.Rel(filepath.Clean(parent), filepath.Clean(child))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// مسیر ذخیره‌ی مؤثر برای یک کاربر (خالی = <data>/files)
func (a *App) storeOrDefault(store string) string {
	if store == "" {
		return filepath.Join(a.dir, "files")
	}
	return store
}

// بررسی مسیری که مدیر برای کاربر تعیین می‌کند. خروجی: مسیر پاک‌شده («» = پیش‌فرض)
func (a *App) validateStore(p string) (string, error) {
	p = strings.TrimSpace(strings.Trim(strings.TrimSpace(p), `"`))
	if p == "" {
		return "", nil
	}
	if id, ok := ftpID(p); ok {
		if a.ftpCopy(id) == nil {
			return "", errors.New("این سرور FTP تعریف نشده است.")
		}
		return p, nil
	}
	if !filepath.IsAbs(p) {
		return "", errors.New("مسیر باید کامل باشد (مثلاً D:\\AvandFiles\\ali).")
	}
	p = filepath.Clean(p)
	if filepath.Dir(p) == p {
		return "", errors.New("ریشه‌ی درایو مجاز نیست؛ یک پوشه بسازید.")
	}
	// نباید روی پوشه‌ی داده‌ی خود برنامه (db.json، thumbs، …) یا درونش بیفتد، مگر همان files پیش‌فرض
	def := filepath.Join(a.dir, "files")
	if samePath(p, def) {
		return "", nil
	}
	if samePath(p, a.dir) || within(a.dir, p) || within(p, a.dir) {
		return "", errors.New("این مسیر با پوشه‌ی داده‌ی خود آوند تداخل دارد.")
	}
	if _, err := a.ensureStore(p); err != nil {
		return "", errors.New("ساخت یا نوشتن در این مسیر ممکن نیست: " + err.Error())
	}
	return p, nil
}

// پوشه را (در صورت نبودن) می‌سازد و قابل‌نوشتن‌بودنش را می‌سنجد
func (a *App) ensureStore(store string) (string, error) {
	d := a.storeOrDefault(store)
	if err := os.MkdirAll(d, 0o700); err != nil {
		return "", err
	}
	t, err := os.CreateTemp(d, ".probe-*")
	if err != nil {
		return "", err
	}
	t.Close()
	os.Remove(t.Name())
	return d, nil
}

// پاک‌کردن موقت‌های نیمه‌کاره‌ی آپلود در همه‌ی مسیرهای ذخیره (هنگام شروع)
func (a *App) cleanStoreTmp() {
	seen := map[string]bool{}
	dirs := []string{filepath.Join(a.dir, "files")}
	a.db.mu.RLock()
	for _, u := range a.db.Users {
		if _, isFTP := ftpID(u.Store); u.Store != "" && !isFTP {
			dirs = append(dirs, u.Store)
		}
	}
	a.db.mu.RUnlock()
	for _, d := range dirs {
		if seen[d] {
			continue
		}
		seen[d] = true
		es, _ := os.ReadDir(d)
		for _, e := range es {
			if strings.HasPrefix(e.Name(), ".up-") || strings.HasPrefix(e.Name(), ".probe-") {
				_ = os.Remove(filepath.Join(d, e.Name()))
			}
		}
	}
}
