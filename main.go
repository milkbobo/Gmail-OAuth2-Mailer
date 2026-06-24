package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/gmail/v1"
	oauth2v2 "google.golang.org/api/oauth2/v2"
	"google.golang.org/api/option"
)

// 配置文件名
const tokenFile = "token_data.json"

func main() {
	//ctx := context.Background()

	// 1. 读取 Google Cloud 下载的 credentials.json
	b, err := os.ReadFile("credentials.json")
	if err != nil {
		log.Fatalf("无法读取 credentials.json: %v", err)
	}

	// 2. 设置权限范围：发送邮件 + 获取用户信息(登录)
	config, err := google.ConfigFromJSON(b,
		gmail.GmailSendScope,
		oauth2v2.UserinfoEmailScope,
	)
	if err != nil {
		log.Fatalf("解析配置失败: %v", err)
	}

	// 3. 获取/加载 Token (包含 Refresh Token)
	getClient(config)
	//client := getClient(config)
	//
	//// 4. 展示“登录”成功：获取当前登录的用户邮箱
	//showUserInfo(ctx, client)

	//// 5. 执行发送邮件功能
	//fmt.Println("\n正在准备发送邮件...")
	//srv, _ := gmail.NewService(ctx, option.WithHTTPClient(client))
	//err = sendEmail(srv, "recipient@example.com", "Go OAuth2 测试邮件", "这是一封包含登录授权和发送功能的测试邮件。")
	//if err != nil {
	//	log.Fatalf("邮件发送失败: %v", err)
	//}
	//fmt.Println("邮件发送成功！")
}

// getClient 负责加载本地 Token 或发起新授权
func getClient(config *oauth2.Config) *http.Client {
	tok, err := tokenFromFile(tokenFile)
	if err != nil {
		// 如果本地没找到或解析失败，则去 Web 授权
		tok = getTokenFromWeb(config)
		saveToken(tokenFile, tok)
	}
	// config.Client 会自动根据 Refresh Token 刷新过期的 Access Token
	return config.Client(context.Background(), tok)
}

// getTokenFromWeb 启动本地服务器捕获授权码
func getTokenFromWeb(config *oauth2.Config) *oauth2.Token {
	// 重点：AccessTypeOffline 才能拿到 refresh_token
	// 重点：ApprovalPromptForce 确保在测试阶段重复获取 refresh_token
	authURL := config.AuthCodeURL("state-token",
		oauth2.AccessTypeOffline)

	fmt.Printf("请在浏览器中打开此链接并授权: \n%v\n", authURL)

	codeCh := make(chan string)
	server := &http.Server{Addr: ":8080"}
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		code := r.URL.Query().Get("code")
		if code != "" {
			fmt.Fprintf(w, "授权成功！请回到终端查看。")
			codeCh <- code
		}
	})

	go server.ListenAndServe()
	code := <-codeCh
	server.Shutdown(context.Background())

	tok, err := exchangeTokenByHTTP(context.TODO(), config, code)
	if err != nil {
		log.Fatalf("交换 Token 失败: %v", err)
	}
	return tok
}

// exchangeTokenByHTTP 手写 HTTP 调用，等价于 config.Exchange(ctx, code)。
//
// 实现原理（参考 golang.org/x/oauth2 库内部）：
//  1. 构造 application/x-www-form-urlencoded 表单
//  2. POST 到 config.Endpoint.TokenURL（Google 为 https://oauth2.googleapis.com/token）
//  3. Google 要求 client_id/client_secret 放表单参数（AuthStyleInParams），而非 Header
//  4. 解析 JSON 响应，取出 access_token / refresh_token / expires_in 等
func exchangeTokenByHTTP(ctx context.Context, config *oauth2.Config, code string) (*oauth2.Token, error) {
	// 1. 构造表单参数（与库内 url.Values 完全一致）
	v := url.Values{
		"grant_type": {"authorization_code"},
		"code":       {code},
	}
	if config.RedirectURL != "" {
		v.Set("redirect_uri", config.RedirectURL)
	}
	// Google 使用 AuthStyleInParams：把 client_id / client_secret 放进表单
	if config.ClientID != "" {
		v.Set("client_id", config.ClientID)
	}
	if config.ClientSecret != "" {
		v.Set("client_secret", config.ClientSecret)
	}

	// 2. 构造 POST 请求，Content-Type 必须是表单
	tokenURL := config.Endpoint.TokenURL
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(v.Encode()))
	if err != nil {
		return nil, fmt.Errorf("构造请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	// 3. 发送请求
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求 Token 端点失败: %w", err)
	}
	defer resp.Body.Close()

	// 4. 读取响应体（限制 1MB，与库一致，防止异常大响应）
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("读取响应失败: %w", err)
	}

	// 5. 非 2xx 视为失败，把原始响应体回吐出来便于排错
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("Token 端点返回 %s: %s", resp.Status, body)
	}

	// 6. 解析 JSON 响应（Google 默认返回 JSON）
	var tj struct {
		AccessToken  string `json:"access_token"`
		TokenType    string `json:"token_type"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"` // 秒
		IDToken      string `json:"id_token"`
		Scope        string `json:"scope"`
	}
	if err := json.Unmarshal(body, &tj); err != nil {
		return nil, fmt.Errorf("解析 Token JSON 失败: %w (body: %s)", err, body)
	}

	tok := &oauth2.Token{
		AccessToken:  tj.AccessToken,
		TokenType:    tj.TokenType,
		RefreshToken: tj.RefreshToken,
	}
	if tj.ExpiresIn > 0 {
		tok.Expiry = time.Now().Add(time.Duration(tj.ExpiresIn) * time.Second)
	}

	// 把原始字段保留下来，便于后续使用（如 id_token）
	tok.WithExtra(map[string]interface{}{
		"id_token": tj.IDToken,
		"scope":    tj.Scope,
	})

	return tok, nil
}

// showUserInfo 展示当前通过 OAuth 登录的用户信息
func showUserInfo(ctx context.Context, client *http.Client) {
	oauth2Service, err := oauth2v2.NewService(ctx, option.WithHTTPClient(client))
	if err != nil {
		log.Printf("无法创建身份验证服务: %v", err)
		return
	}
	userinfo, err := oauth2Service.Userinfo.V2.Me.Get().Do()
	if err != nil {
		log.Printf("无法获取用户信息: %v", err)
		return
	}
	fmt.Printf("\n--- 登录信息 ---\n")
	fmt.Printf("成功以用户身份登录: %s\n", userinfo.Email)
	fmt.Println("-----------------")
}

// sendEmail 构建并发送 Raw 格式邮件
func sendEmail(srv *gmail.Service, to, subject, body string) error {
	msgStr := fmt.Sprintf("From: me\r\n"+
		"To: %s\r\n"+
		"Subject: %s\r\n"+
		"\r\n"+
		"%s", to, subject, body)

	var message gmail.Message
	message.Raw = base64.URLEncoding.EncodeToString([]byte(msgStr))

	_, err := srv.Users.Messages.Send("me", &message).Do()
	return err
}

// 工具函数：从文件读取 Token
func tokenFromFile(file string) (*oauth2.Token, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	tok := &oauth2.Token{}
	err = json.NewDecoder(f).Decode(tok)
	return tok, err
}

// 工具函数：保存 Token 到文件
func saveToken(path string, token *oauth2.Token) {
	fmt.Printf("保存 Token 到: %s\n", path)
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		log.Fatalf("无法保存 Token: %v", err)
	}
	defer f.Close()
	json.NewEncoder(f).Encode(token)
}

func init() {
	// 所有出站 HTTP 请求都走本地代理
	proxy, err := url.Parse("http://127.0.0.1:10808")
	if err != nil {
		log.Fatalf("解析代理地址失败: %v", err)
	}
	// 直接替换 DefaultTransport：
	//   - http.DefaultClient（exchangeTokenByHTTP 用）自动走代理
	//   - config.Client 内部刷新 token、gmail/userinfo API 调用也会回退到 DefaultClient，同样走代理
	//   - 本地 :8080 回调服务器是入站监听器，不经过 transport，不受影响
	http.DefaultTransport = &http.Transport{
		Proxy: http.ProxyURL(proxy),
		// 拨号到代理本身时仍强制 IPv4
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp4", addr)
		},
	}
}
