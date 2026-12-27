// Package connect carries only the remote workspace HTTP API on a host-initiated TLS connection.
package connect

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
)

type Credential struct {
	Origin string
	ID     string
	Token  string
	Name   string
}

type Account struct {
	User, Password, Name string
	Desktop              bool
}

func Origin(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSuffix(strings.TrimSpace(raw), "/"))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Path != "" || u.String() != "https://"+u.Host || strings.Contains(u.Host, "%") {
		return "", errors.New("请填写账号服务器的 HTTPS 地址")
	}
	if strings.HasSuffix(u.Host, ":") {
		return "", errors.New("HTTPS 端口无效")
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return "", errors.New("HTTPS 端口无效")
		}
		if n == 443 {
			u.Host = strings.TrimSuffix(u.Host, ":"+p)
		}
	}
	return "https://" + strings.ToLower(u.Host), nil
}

func Enroll(ctx context.Context, client *http.Client, origin string, a Account) (Credential, error) {
	var cred Credential
	origin, err := Origin(origin)
	if err != nil {
		return cred, err
	}
	b, err := json.Marshal(a)
	if err != nil {
		return cred, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", origin+"/connect/register", bytes.NewReader(b))
	if err != nil {
		return cred, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", origin)
	cl := *client
	cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	cl.Timeout = 15 * time.Second
	res, err := cl.Do(req)
	if err != nil {
		return cred, err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 401:
		return cred, errors.New("账号或密码错误")
	case 429:
		return cred, errors.New("尝试过于频繁，请稍后重试")
	case 200:
	default:
		return cred, errors.New("无法添加设备，请检查服务器地址、设备名称和数量")
	}
	if json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&cred) != nil || len(cred.Token) < 32 || len(cred.ID) != 32 {
		return Credential{}, errors.New("设备注册响应无效")
	}
	cred.Origin = origin
	cred.Name = a.Name
	return cred, nil
}

type Device struct {
	ID, Name       string
	Online, Worker bool
}

func (c Credential) Devices(ctx context.Context, client *http.Client) ([]Device, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", c.Origin+"/connect/devices", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	cl := *client
	cl.Timeout = 8 * time.Second
	cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var rows []Device
	if res.StatusCode == 403 {
		return nil, errors.New("请断开并重新连接本机，授权设备列表和扫码登录")
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&rows) != nil {
		return nil, errors.New("无法读取设备，请检查账号服务版本和连接")
	}
	return rows, nil
}

func (c Credential) PhoneInvite(ctx context.Context, client *http.Client, cancel bool) (string, error) {
	path := c.Origin + "/connect/invite"
	if cancel {
		path += "?cancel=1"
	}
	req, err := http.NewRequestWithContext(ctx, "POST", path, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Origin", c.Origin)
	cl := *client
	cl.Timeout = 10 * time.Second
	cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := cl.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode == 204 && cancel {
		return "", nil
	}
	if res.StatusCode == 403 {
		return "", errors.New("请先在我的设备中断开并重新连接本机，授权扫码登录")
	}
	var grant struct{ Token string }
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1024)).Decode(&grant) != nil || len(grant.Token) < 32 {
		return "", errors.New("无法生成二维码，请检查账号服务器连接和版本")
	}
	return c.Origin + "/connect/phone#" + grant.Token, nil
}

// A single HTTP/2 connection multiplexes events and commands, including cancellation.
func protocols() *http.Protocols {
	p := new(http.Protocols)
	p.SetUnencryptedHTTP2(true)
	return p
}
func health() *http.HTTP2Config {
	return &http.HTTP2Config{SendPingTimeout: 25 * time.Second, PingTimeout: 10 * time.Second, WriteByteTimeout: 30 * time.Second}
}

func Attach(ctx context.Context, ws *websocket.Conn) (*http.ClientConn, error) {
	conn := websocket.NetConn(ctx, ws, websocket.MessageBinary)
	t := &http.Transport{Protocols: protocols(), HTTP2: health(), DialContext: func(context.Context, string, string) (net.Conn, error) { return conn, nil }}
	return t.NewClientConn(ctx, "http", "orvix:80")
}

type listener struct {
	net.Conn
	done chan struct{}
}

func (l *listener) Accept() (net.Conn, error) {
	if l.done == nil {
		l.done = make(chan struct{})
		return l.Conn, nil
	}
	<-l.done
	return nil, net.ErrClosed
}
func (l *listener) Addr() net.Addr { return l.LocalAddr() }

var ErrRevoked = errors.New("账号已移除此设备，请重新登录")

func (c Credential) serve(ctx context.Context, client *http.Client, handler http.Handler, status func(string)) error {
	if _, err := Origin(c.Origin); err != nil {
		return err
	}
	cl := *client
	cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	cl.Timeout = 15 * time.Second
	cl.Jar = nil
	ws, res, err := websocket.Dial(ctx, c.Origin+"/connect/tunnel", &websocket.DialOptions{CompressionMode: websocket.CompressionNoContextTakeover, CompressionThreshold: 1024, HTTPClient: &cl, HTTPHeader: http.Header{"Authorization": {"Bearer " + c.Token}}})
	if err != nil {
		if res != nil && res.StatusCode == 401 {
			return ErrRevoked
		}
		return err
	}
	defer ws.CloseNow()
	stop := context.AfterFunc(ctx, func() { ws.CloseNow() })
	defer stop()
	l := &listener{Conn: websocket.NetConn(ctx, ws, websocket.MessageBinary)}
	srv := &http.Server{Handler: handler, Protocols: protocols(), HTTP2: health(), MaxHeaderBytes: 16384, ReadHeaderTimeout: 15 * time.Second,
		ConnState: func(_ net.Conn, s http.ConnState) {
			if s == http.StateClosed {
				close(l.done)
			}
		}}
	status("在线")
	return srv.Serve(l)
}

func (c Credential) Run(ctx context.Context, client *http.Client, handler http.Handler, status func(string)) {
	delay := time.Second
	for ctx.Err() == nil {
		err := c.serve(ctx, client, handler, func(s string) { delay = time.Second; status(s) })
		if errors.Is(err, ErrRevoked) {
			status(err.Error())
			return
		}
		if ctx.Err() != nil {
			return
		}
		status("正在重连")
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(30*time.Second, delay*2)
	}
}

// Unregister only revokes this host, never any browser session or another machine.
func (c Credential) Unregister(ctx context.Context, client *http.Client) error {
	req, err := http.NewRequestWithContext(ctx, "POST", c.Origin+"/connect/unregister", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Origin", c.Origin)
	req.Header.Set("Authorization", "Bearer "+c.Token)
	cl := *client
	cl.Timeout = 4 * time.Second
	cl.Jar = nil
	cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := cl.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 204 && res.StatusCode != 401 {
		return errors.New("无法从账号移除本机")
	}
	return nil
}
