package main

import (
	"net/http"
	"path"
	"strings"
)

func (a *App) ftpAdminRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/admin/ftp", a.adminFTPList)
	mux.HandleFunc("POST /api/admin/ftp", a.adminFTPSave)
	mux.HandleFunc("POST /api/admin/ftp/test", a.adminFTPTest)
	mux.HandleFunc("POST /api/admin/ftp/delete", a.adminFTPDelete)
}

func (a *App) adminFTPList(w http.ResponseWriter, r *http.Request) {
	if a.needAdmin(w, r) == nil {
		return
	}
	type row struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		Host       string `json:"host"`
		Port       int    `json:"port"`
		User       string `json:"user"`
		HasPass    bool   `json:"has_pass"`
		Dir        string `json:"dir"`
		TLS        bool   `json:"tls"`
		SkipVerify bool   `json:"skip_verify"`
		Users      int    `json:"users"`
	}
	a.db.mu.RLock()
	out := []row{}
	for _, s := range a.db.FTPs {
		x := row{s.ID, s.Name, s.Host, s.Port, s.User, s.Pass != "", s.Dir, s.TLS, s.SkipVerify, 0}
		for _, u := range a.db.Users {
			if u.Store == ftpPrefix+s.ID {
				x.Users++
			}
		}
		out = append(out, x)
	}
	a.db.mu.RUnlock()
	writeJSON(w, 200, map[string]any{"ok": true, "servers": out})
}

// {id?, name, host, port, user, pass? (نبودنش هنگام ویرایش = بدون تغییر), dir, tls, skip_verify}
func (a *App) adminFTPSave(w http.ResponseWriter, r *http.Request) {
	if a.needAdmin(w, r) == nil {
		return
	}
	var b struct {
		ID         string  `json:"id"`
		Name       string  `json:"name"`
		Host       string  `json:"host"`
		Port       int     `json:"port"`
		User       string  `json:"user"`
		Pass       *string `json:"pass"`
		Dir        string  `json:"dir"`
		TLS        bool    `json:"tls"`
		SkipVerify bool    `json:"skip_verify"`
	}
	if !decodeJSON(w, r, &b) {
		return
	}
	b.Name, b.Host, b.User = strings.TrimSpace(b.Name), strings.TrimSpace(b.Host), strings.TrimSpace(b.User)
	if b.Name == "" || len([]rune(b.Name)) > 60 {
		fail(w, 400, "نام سرور نامعتبر است.")
		return
	}
	if b.Host == "" || strings.ContainsAny(b.Host, " /\\@") {
		fail(w, 400, "آدرس سرور نامعتبر است (فقط نام یا IP، بدون ftp://).")
		return
	}
	if b.Port == 0 {
		b.Port = 21
	}
	if b.Port < 1 || b.Port > 65535 {
		fail(w, 400, "پورت نامعتبر است.")
		return
	}
	dir := path.Clean("/" + strings.ReplaceAll(strings.TrimSpace(b.Dir), "\\", "/"))
	if dir == "/" && strings.TrimSpace(b.Dir) == "" {
		dir = "/avand"
	}
	a.db.mu.Lock()
	defer a.db.mu.Unlock()
	var s *FTPServer
	if b.ID != "" {
		for _, x := range a.db.FTPs {
			if x.ID == b.ID {
				s = x
			}
		}
		if s == nil {
			fail(w, 404, "سرور پیدا نشد.")
			return
		}
	} else {
		s = &FTPServer{ID: randHex(5)}
		a.db.FTPs = append(a.db.FTPs, s)
	}
	s.Name, s.Host, s.Port, s.User, s.Dir, s.TLS, s.SkipVerify = b.Name, b.Host, b.Port, b.User, dir, b.TLS, b.SkipVerify
	if b.Pass != nil {
		s.Pass = *b.Pass
	}
	a.db.touch()
	writeJSON(w, 200, map[string]any{"ok": true, "id": s.ID})
}

func (a *App) adminFTPTest(w http.ResponseWriter, r *http.Request) {
	if a.needAdmin(w, r) == nil {
		return
	}
	var b struct{ ID string }
	if !decodeJSON(w, r, &b) {
		return
	}
	s := a.ftpCopy(b.ID)
	if s == nil {
		fail(w, 404, "سرور پیدا نشد.")
		return
	}
	if err := s.test(); err != nil {
		fail(w, 502, "اتصال ناموفق: "+err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (a *App) adminFTPDelete(w http.ResponseWriter, r *http.Request) {
	if a.needAdmin(w, r) == nil {
		return
	}
	var b struct{ ID string }
	if !decodeJSON(w, r, &b) {
		return
	}
	key := ftpPrefix + b.ID
	a.db.mu.Lock()
	defer a.db.mu.Unlock()
	for _, u := range a.db.Users {
		if u.Store == key {
			fail(w, 409, "این سرور هنوز به یک کاربر داده شده است.")
			return
		}
	}
	for _, f := range a.db.Files {
		if f.Dir == key {
			fail(w, 409, "هنوز فایل‌هایی روی این سرور هست؛ حذفش فایل‌ها را غیرقابل‌دسترس می‌کند.")
			return
		}
	}
	keep := a.db.FTPs[:0]
	for _, s := range a.db.FTPs {
		if s.ID != b.ID {
			keep = append(keep, s)
		}
	}
	a.db.FTPs = keep
	a.db.touch()
	writeJSON(w, 200, map[string]any{"ok": true})
}
