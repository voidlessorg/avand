package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPerUserStore(t *testing.T) {
	a, srv := newApp(t)
	a.db.CentralOff = true // بدون کپچا
	admin := &client{t, srv, map[string]string{}}
	code, _, _ := admin.do("POST", "/setup", map[string]string{"username": "boss", "password": "password1"})
	eq(t, code, 200, "setup")
	_, m, _ := admin.do("POST", "/api/admin/codes", map[string]any{"count": 1, "quota": 0})
	ac := m["codes"].([]any)[0].(string)
	ali := &client{t, srv, map[string]string{}}
	code, _, _ = ali.do("POST", "/register", map[string]string{"code": ac, "username": "ali", "password": "password1"})
	eq(t, code, 200, "register")
	_, m, _ = admin.do("GET", "/api/admin/users", nil)
	var aliID string
	for _, u := range m["users"].([]any) {
		if u.(map[string]any)["username"] == "ali" {
			aliID = u.(map[string]any)["id"].(string)
		}
	}
	if aliID == "" {
		t.Fatal("ali not found")
	}

	// مسیرهای نامعتبر
	for _, bad := range []string{"relative/path", a.dir, filepath.Join(a.dir, "thumbs")} {
		code, _, _ = admin.do("POST", "/api/admin/user", map[string]any{"id": aliID, "store": bad})
		eq(t, code, 400, "reject "+bad)
	}
	// غیرمدیر نمی‌تواند مسیر عوض کند
	code, _, _ = ali.do("POST", "/api/admin/user", map[string]any{"id": aliID, "store": t.TempDir()})
	if code == 200 {
		t.Fatal("non-admin changed store")
	}

	store1 := filepath.Join(t.TempDir(), "ali-files") // هنوز وجود ندارد؛ باید ساخته شود
	code, _, _ = admin.do("POST", "/api/admin/user", map[string]any{"id": aliID, "store": store1})
	eq(t, code, 200, "set store")

	code, m, _ = ali.do("POST", "/api/upload?name=a.txt", []byte("hello-ali"))
	eq(t, code, 200, "upload ali")
	id1 := m["file"].(map[string]any)["id"].(string)
	if b, err := os.ReadFile(filepath.Join(store1, id1)); err != nil || string(b) != "hello-ali" {
		t.Fatalf("file not in ali store: %v", err)
	}
	if _, err := os.Stat(filepath.Join(a.dir, "files", id1)); err == nil {
		t.Fatal("ali file leaked into default dir")
	}
	code, _, resp := ali.do("GET", "/f/"+id1, nil)
	eq(t, code, 200, "serve from custom store")
	_ = resp

	// مدیر هنوز در مسیر پیش‌فرض ذخیره می‌کند
	code, m, _ = admin.do("POST", "/api/upload?name=b.txt", []byte("hello-boss"))
	eq(t, code, 200, "upload boss")
	id2 := m["file"].(map[string]any)["id"].(string)
	if _, err := os.Stat(filepath.Join(a.dir, "files", id2)); err != nil {
		t.Fatal("boss file not in default dir")
	}

	// تغییر مسیر: فایل قبلی همچنان در دسترس، فایل جدید در مسیر جدید
	store2 := t.TempDir()
	code, _, _ = admin.do("POST", "/api/admin/user", map[string]any{"id": aliID, "store": store2})
	eq(t, code, 200, "change store")
	code, m, _ = ali.do("POST", "/api/upload?name=c.txt", []byte("second"))
	eq(t, code, 200, "upload after change")
	id3 := m["file"].(map[string]any)["id"].(string)
	if _, err := os.Stat(filepath.Join(store2, id3)); err != nil {
		t.Fatal("new file not in new store")
	}
	code, _, _ = ali.do("GET", "/f/"+id1, nil)
	eq(t, code, 200, "old file still served")

	// حذف: فایل از مسیرِ خودش پاک می‌شود
	code, _, _ = ali.do("POST", "/api/files/delete", map[string]any{"ids": []string{id1, id3}})
	eq(t, code, 200, "delete")
	for _, p := range []string{filepath.Join(store1, id1), filepath.Join(store2, id3)} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("not removed: %s", p)
		}
	}
	// برگشت به پیش‌فرض
	code, _, _ = admin.do("POST", "/api/admin/user", map[string]any{"id": aliID, "store": ""})
	eq(t, code, 200, "reset store")
}
