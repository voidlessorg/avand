package main

// ذخیره‌سازی روی سرور FTP.
// مدیر چند «سرور FTP» تعریف می‌کند و به هر کاربر یکی را (یا مسیر محلی را) برای فایل‌های جدیدش می‌دهد.
// مقدار Store کاربر و Dir فایل برای FTP به شکل "ftp:<id>" است؛ رمز FTP فقط در db.json نگه داشته می‌شود.

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jlaffaye/ftp"
)

type FTPServer struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Host       string `json:"host"`
	Port       int    `json:"port"`
	User       string `json:"user"`
	Pass       string `json:"pass"`
	Dir        string `json:"dir"`         // پوشه‌ی ریشه‌ی آوند روی سرور FTP
	TLS        bool   `json:"tls"`         // FTPS صریح (AUTH TLS)
	SkipVerify bool   `json:"skip_verify"` // پذیرفتن گواهی خودامضا
}

const ftpPrefix = "ftp:"

func ftpID(store string) (string, bool) {
	if strings.HasPrefix(store, ftpPrefix) {
		return strings.TrimPrefix(store, ftpPrefix), true
	}
	return "", false
}

func (a *App) ftpCopy(id string) *FTPServer {
	a.db.mu.RLock()
	defer a.db.mu.RUnlock()
	for _, s := range a.db.FTPs {
		if s.ID == id {
			c := *s
			return &c
		}
	}
	return nil
}

// اتصال + ورود + رفتن به پوشه‌ی ریشه (در صورت نبودن ساخته می‌شود)
func (s *FTPServer) dial() (*ftp.ServerConn, error) {
	opts := []ftp.DialOption{ftp.DialWithTimeout(15 * time.Second)}
	if s.TLS {
		opts = append(opts, ftp.DialWithExplicitTLS(&tls.Config{ServerName: s.Host, InsecureSkipVerify: s.SkipVerify}))
	}
	port := s.Port
	if port <= 0 {
		port = 21
	}
	c, err := ftp.Dial(net.JoinHostPort(s.Host, strconv.Itoa(port)), opts...)
	if err != nil {
		return nil, err
	}
	user, pass := s.User, s.Pass
	if user == "" {
		user, pass = "anonymous", "anonymous@avand"
	}
	if err := c.Login(user, pass); err != nil {
		_ = c.Quit()
		return nil, err
	}
	if d := strings.Trim(s.Dir, "/"); d != "" {
		cur := ""
		for _, seg := range strings.Split(d, "/") {
			cur += "/" + seg
			_ = c.MakeDir(cur) // اگر وجود داشته باشد خطا می‌دهد؛ مهم نیست
		}
		if err := c.ChangeDir("/" + d); err != nil {
			_ = c.Quit()
			return nil, fmt.Errorf("پوشه‌ی %s روی سرور باز نشد: %v", "/"+d, err)
		}
	}
	return c, nil
}

// آپلود امن: اول با پسوند .part و بعد تغییر نام
func (s *FTPServer) put(id, local string) error {
	c, err := s.dial()
	if err != nil {
		return err
	}
	defer c.Quit()
	fh, err := os.Open(local)
	if err != nil {
		return err
	}
	defer fh.Close()
	if err := c.Stor(id+".part", fh); err != nil {
		_ = c.Delete(id + ".part")
		return err
	}
	return c.Rename(id+".part", id)
}

func (s *FTPServer) delMany(ids []string) {
	if len(ids) == 0 {
		return
	}
	c, err := s.dial()
	if err != nil {
		return
	}
	defer c.Quit()
	for _, id := range ids {
		_ = c.Delete(id)
	}
}

func (s *FTPServer) download(id, dst string) error {
	c, err := s.dial()
	if err != nil {
		return err
	}
	defer c.Quit()
	resp, err := c.Retr(id)
	if err != nil {
		return err
	}
	defer resp.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, resp); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	return out.Close()
}

// آزمایش: اتصال، ورود، ساخت پوشه، نوشتن و پاک‌کردن یک فایل آزمایشی
func (s *FTPServer) test() error {
	c, err := s.dial()
	if err != nil {
		return err
	}
	defer c.Quit()
	name := ".avand-test-" + randHex(4)
	if err := c.Stor(name, strings.NewReader("avand")); err != nil {
		return fmt.Errorf("نوشتن در پوشه ممکن نیست: %v", err)
	}
	return c.Delete(name)
}

// ---- خواندن با قابلیت Seek (برای Range ویدیو/صوت) ----

type ftpReader struct {
	srv  *FTPServer
	c    *ftp.ServerConn
	name string
	size int64
	off  int64
	resp *ftp.Response
}

// اتصال همان لحظه برقرار می‌شود تا خطا قبل از ارسال هدر HTTP معلوم شود
func (s *FTPServer) reader(id string, size int64) (io.ReadSeekCloser, error) {
	c, err := s.dial()
	if err != nil {
		return nil, err
	}
	return &ftpReader{srv: s, c: c, name: id, size: size}, nil
}

func (r *ftpReader) closeStream() {
	if r.resp != nil {
		if err := r.resp.Close(); err != nil && r.c != nil { // انتقال نیمه‌کاره: اتصال کنترلی را دور بینداز
			_ = r.c.Quit()
			r.c = nil
		}
		r.resp = nil
	}
}

func (r *ftpReader) Read(p []byte) (int, error) {
	if r.off >= r.size {
		return 0, io.EOF
	}
	if r.resp == nil {
		if r.c == nil {
			c, err := r.srv.dial()
			if err != nil {
				return 0, err
			}
			r.c = c
		}
		resp, err := r.c.RetrFrom(r.name, uint64(r.off))
		if err != nil {
			return 0, err
		}
		r.resp = resp
	}
	n, err := r.resp.Read(p)
	r.off += int64(n)
	if err == io.EOF {
		r.closeStream()
		if n > 0 {
			return n, nil
		}
		if r.off < r.size {
			return 0, io.ErrUnexpectedEOF
		}
	}
	return n, err
}

func (r *ftpReader) Seek(off int64, whence int) (int64, error) {
	var abs int64
	switch whence {
	case io.SeekStart:
		abs = off
	case io.SeekCurrent:
		abs = r.off + off
	case io.SeekEnd:
		abs = r.size + off
	default:
		return 0, errors.New("seek: whence نامعتبر")
	}
	if abs < 0 {
		return 0, errors.New("seek: موقعیت منفی")
	}
	if abs != r.off {
		r.closeStream()
		r.off = abs
	}
	return abs, nil
}

func (r *ftpReader) Close() error {
	r.closeStream()
	if r.c != nil {
		_ = r.c.Quit()
		r.c = nil
	}
	return nil
}

// ---- یکپارچه‌سازی با فایل‌ها ----

func (a *App) openFile(f *File) (io.ReadSeekCloser, error) {
	if id, ok := ftpID(f.Dir); ok {
		srv := a.ftpCopy(id)
		if srv == nil {
			return nil, errors.New("ftp server removed")
		}
		return srv.reader(f.ID, f.Size)
	}
	return os.Open(a.filePath(f))
}

// برای ساخت بندانگشتی: مسیر محلیِ فایل؛ برای FTP یک نسخه‌ی موقت دانلود می‌شود
func (a *App) localCopy(f *File) (path string, cleanup func(), err error) {
	if id, ok := ftpID(f.Dir); ok {
		srv := a.ftpCopy(id)
		if srv == nil {
			return "", nil, errors.New("ftp server removed")
		}
		tmp := filepath.Join(a.dir, "tmp", "th-"+randHex(6))
		if err := srv.download(f.ID, tmp); err != nil {
			return "", nil, err
		}
		return tmp, func() { os.Remove(tmp) }, nil
	}
	return a.filePath(f), func() {}, nil
}

func (a *App) removeFilesData(files []File) {
	byFTP := map[string][]string{}
	for _, f := range files {
		_ = os.Remove(filepath.Join(a.dir, "thumbs", f.ID+".jpg"))
		if id, ok := ftpID(f.Dir); ok {
			byFTP[id] = append(byFTP[id], f.ID)
			continue
		}
		_ = os.Remove(a.filePath(&f))
	}
	for id, ids := range byFTP {
		if srv := a.ftpCopy(id); srv != nil {
			srv.delMany(ids)
		}
	}
}
