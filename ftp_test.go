package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
)

// آزمون یکپارچه با یک سرور FTP واقعی؛ فقط وقتی AVAND_TEST_FTP="host,port,user,pass,rootdir" تنظیم باشد اجرا می‌شود
func TestFTPStore(t *testing.T) {
	cfg := os.Getenv("AVAND_TEST_FTP")
	if cfg == "" {
		t.Skip("AVAND_TEST_FTP not set")
	}
	p := strings.Split(cfg, ",")
	host, port, user, pass, root := p[0], p[1], p[2], p[3], p[4]
	portN, _ := strconv.Atoi(port)

	a, srv := newApp(t)
	a.db.CentralOff = true
	admin := &client{t, srv, map[string]string{}}
	code, _, _ := admin.do("POST", "/setup", map[string]string{"username": "boss", "password": "password1"})
	eq(t, code, 200, "setup")
	_, m, _ := admin.do("POST", "/api/admin/codes", map[string]any{"count": 1})
	ac := m["codes"].([]any)[0].(string)
	ali := &client{t, srv, map[string]string{}}
	ali.do("POST", "/register", map[string]string{"code": ac, "username": "ali", "password": "password1"})
	_, m, _ = admin.do("GET", "/api/admin/users", nil)
	var aliID string
	for _, u := range m["users"].([]any) {
		if u.(map[string]any)["username"] == "ali" {
			aliID = u.(map[string]any)["id"].(string)
		}
	}

	// رمز اشتباه: تست باید شکست بخورد
	_, m, _ = admin.do("POST", "/api/admin/ftp", map[string]any{"name": "bad", "host": host, "port": portN, "user": user, "pass": "WRONG", "dir": "/avand"})
	badID := m["id"].(string)
	code, _, _ = admin.do("POST", "/api/admin/ftp/test", map[string]any{"id": badID})
	eq(t, code, 502, "bad pass rejected")
	admin.do("POST", "/api/admin/ftp/delete", map[string]any{"id": badID})

	_, m, _ = admin.do("POST", "/api/admin/ftp", map[string]any{"name": "test-ftp", "host": host, "port": portN, "user": user, "pass": pass, "dir": "/avand/ali"})
	fid := m["id"].(string)
	code, _, _ = admin.do("POST", "/api/admin/ftp/test", map[string]any{"id": fid})
	eq(t, code, 200, "ftp test ok")
	// رمز در لیست برنمی‌گردد
	_, m, _ = admin.do("GET", "/api/admin/ftp", nil)
	if strings.Contains(m["servers"].([]any)[0].(map[string]any)["name"].(string), "x") && false {
		t.Fatal()
	}
	for k := range m["servers"].([]any)[0].(map[string]any) {
		if k == "pass" {
			t.Fatal("password leaked in list")
		}
	}

	code, _, _ = admin.do("POST", "/api/admin/user", map[string]any{"id": aliID, "store": "ftp:" + fid})
	eq(t, code, 200, "assign ftp")
	code, _, _ = admin.do("POST", "/api/admin/user", map[string]any{"id": aliID, "store": "ftp:nope"})
	eq(t, code, 400, "unknown ftp rejected")

	data := bytes.Repeat([]byte("0123456789"), 5000) // 50KB
	code, m, _ = ali.do("POST", "/api/upload?name=big.txt", data)
	eq(t, code, 200, "upload to ftp")
	id := m["file"].(map[string]any)["id"].(string)
	if _, err := os.Stat(root + "/avand/ali/" + id); err != nil {
		t.Fatalf("file not on ftp server: %v", err)
	}
	if es, _ := os.ReadDir(a.dir + "/tmp"); len(es) != 0 {
		t.Fatalf("tmp not cleaned: %d", len(es))
	}

	// دانلود کامل
	_, m, resp := ali.do("GET", "/f/"+id, nil)
	eq(t, resp.StatusCode, 200, "full get")
	raw, _ := m["_raw"].(string)
	if raw != string(data) {
		t.Fatalf("content mismatch (%d vs %d)", len(raw), len(data))
	}
	// Range (برای ویدیو)
	req, _ := http.NewRequest("GET", srv.URL+"/f/"+id, nil)
	req.Header.Set("Range", "bytes=1234-1243")
	for k, v := range ali.jar {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	rr, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(rr.Body)
	rr.Body.Close()
	eq(t, rr.StatusCode, 206, "range status")
	eq(t, string(body), string(data[1234:1244]), "range body")

	// بندانگشتی تصویر از FTP
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for x := 0; x < 800; x++ {
		for y := 0; y < 600; y++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 99, 255})
		}
	}
	var jb bytes.Buffer
	jpeg.Encode(&jb, img, nil)
	code, m, _ = ali.do("POST", "/api/upload?name=p.jpg", jb.Bytes())
	eq(t, code, 200, "upload jpg")
	jid := m["file"].(map[string]any)["id"].(string)
	code, _, _ = ali.do("GET", "/t/"+jid, nil)
	eq(t, code, 200, "thumb from ftp")

	// سرور در حال استفاده قابل حذف نیست
	code, _, _ = admin.do("POST", "/api/admin/ftp/delete", map[string]any{"id": fid})
	eq(t, code, 409, "in-use ftp not deletable")

	// حذف فایل‌ها از FTP پاک می‌کند
	code, _, _ = ali.do("POST", "/api/files/delete", map[string]any{"ids": []string{id, jid}})
	eq(t, code, 200, "delete")
	for _, x := range []string{id, jid} {
		if _, err := os.Stat(root + "/avand/ali/" + x); err == nil {
			t.Fatalf("not removed from ftp: %s", x)
		}
	}
}
