package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/gorilla/websocket"
	"github.com/patrickmn/go-cache"
	"github.com/robfig/cron/v3"
	"gorm.io/gorm"

	"github.com/railzen/beacon/model"
	"github.com/railzen/beacon/pkg/audit"
	"github.com/railzen/beacon/pkg/mygin"
	"github.com/railzen/beacon/pkg/utils"
	"github.com/railzen/beacon/service/singleton"
)

func setupSeparationTestApp(t *testing.T) (http.Handler, string, string, string) {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	err = db.AutoMigrate(
		&model.Server{},
		&model.User{},
		&model.Notification{},
		&model.AlertRule{},
		&model.Monitor{},
		&model.MonitorHistory{},
		&model.Cron{},
		&model.Transfer{},
		&model.ApiToken{},
		&model.NAT{},
		&model.DDNSProfile{},
		&model.AuditLog{},
		&model.Subscription{},
		&model.CurrencySnapshot{},
		&model.Passkey{},
	)
	if err != nil {
		t.Fatal(err)
	}

	prevDB := singleton.DB
	prevConf := singleton.Conf
	prevLoc := singleton.Loc
	prevCache := singleton.Cache
	prevCron := singleton.Cron
	prevLocalizer := singleton.Localizer
	prevSentinel := singleton.ServiceSentinelShared
	prevServerList := singleton.ServerList
	prevSortedList := singleton.SortedServerList
	prevSortedGuest := singleton.SortedServerListForGuest
	prevApiTokenList := singleton.ApiTokenList
	prevUserTokens := singleton.UserIDToApiTokenList
	prevCycleStore := singleton.AlertsCycleTransferStatsStore

	singleton.DB = db
	singleton.Loc = time.UTC
	singleton.Cache = cache.New(5*time.Minute, 10*time.Minute)
	singleton.Cron = cron.New(cron.WithSeconds(), cron.WithLocation(time.UTC))
	singleton.Conf = &model.Config{
		Language:         "zh-CN",
		Location:         "UTC",
		GRPCHost:         "grpc.example.com",
		GRPCPort:         5555,
		CurrencyAPIKey:   "secret-currency-key",
		BaseCurrency:     "USD",
		CurrencyProvider: "frankfurter",
		MaxTCPPingValue:  300,
	}
	singleton.Conf.Site.Brand = "BEACON-TEST"
	singleton.Conf.Site.CookieName = "beacon-session"
	singleton.Conf.Site.Theme = "default"
	singleton.Conf.Site.DashboardTheme = "default"
	singleton.Conf.Site.AdminPassword = "hashed-admin-pw"
	singleton.Conf.Site.CustomCode = "<!--front-->"
	singleton.Conf.Site.CustomCodeDashboard = "<!--dash-->"
	singleton.Conf.Oauth2.Type = model.ConfigTypeGitHub
	singleton.Conf.Oauth2.Admin = "admin"
	singleton.Conf.Oauth2.ClientSecret = "oauth-secret-xyz"
	singleton.InitLocalizer()
	audit.Init(db)

	adminPlainToken := "admin-session-token-123"
	nonSuperPlainToken := "nonsuper-session-token-456"
	apiPlainToken := "api-token-789"
	adminUser := model.User{
		Common:       model.Common{ID: 1},
		Login:        "admin",
		Name:         "Admin User",
		Token:        utils.HashSessionToken(adminPlainToken),
		TokenExpired: time.Now().UTC().Add(24 * time.Hour),
		SuperAdmin:   true,
	}
	nonSuperUser := model.User{
		Common:       model.Common{ID: 2},
		Login:        "viewer",
		Name:         "Viewer",
		Token:        utils.HashSessionToken(nonSuperPlainToken),
		TokenExpired: time.Now().UTC().Add(24 * time.Hour),
		SuperAdmin:   false,
	}
	if err := db.Create(&adminUser).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&nonSuperUser).Error; err != nil {
		t.Fatal(err)
	}

	apiToken := model.ApiToken{
		UserID: 1,
		Token:  utils.MaskAPIToken(apiPlainToken),
		Hash:   utils.HashAPIToken(apiPlainToken),
		Note:   "ci-read",
	}
	if err := db.Create(&apiToken).Error; err != nil {
		t.Fatal(err)
	}
	singleton.ApiTokenList = map[string]*model.ApiToken{
		apiToken.Token: &apiToken,
	}
	singleton.UserIDToApiTokenList = map[uint64][]string{
		1: {apiToken.Token},
	}

	pubServer := &model.Server{
		Common:     model.Common{ID: 1},
		Name:       "public-node",
		Tag:        "lab",
		Secret:     "pub-agent-secret",
		Note:       "admin note",
		PublicNote: `{"planDataMod":{"bandwidth":"1Gbps"}}`,
		Price:      "10",
		Currency:   "USD",
		PriceUnit:  "月",
		Host:       &model.Host{IP: "1.1.1.1", CountryCode: "us", Version: "1.0.0"},
		State:      &model.HostState{CPU: 12.5},
	}
	hiddenServer := &model.Server{
		Common:       model.Common{ID: 2},
		Name:         "hidden-node",
		Tag:          "private",
		Secret:       "priv-agent-secret",
		HideForGuest: true,
		Host:         &model.Host{IP: "2.2.2.2", CountryCode: "jp", Version: "1.0.0"},
		State:        &model.HostState{CPU: 25.0},
	}
	if err := db.Create(pubServer).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(hiddenServer).Error; err != nil {
		t.Fatal(err)
	}
	singleton.ServerList = map[uint64]*model.Server{
		1: pubServer,
		2: hiddenServer,
	}
	singleton.SortedServerList = []*model.Server{pubServer, hiddenServer}
	singleton.SortedServerListForGuest = []*model.Server{pubServer}

	monitor := model.Monitor{
		Common:              model.Common{ID: 1},
		Name:                "web-check",
		Type:                model.TaskTypeHTTPGet,
		Target:              "https://internal.secret/health",
		Duration:            30,
		EnableShowInService: true,
	}
	if err := db.Create(&monitor).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.MonitorHistory{
		MonitorID: 1,
		ServerID:  1,
		AvgDelay:  25,
		Up:        4,
		Down:      0,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.MonitorHistory{
		MonitorID: 1,
		ServerID:  2,
		AvgDelay:  40,
		Up:        2,
		Down:      0,
	}).Error; err != nil {
		t.Fatal(err)
	}

	dispatchCh := make(chan model.Monitor, 4)
	singleton.NewServiceSentinel(dispatchCh)

	singleton.AlertsCycleTransferStatsStore = map[uint64]*model.CycleTransferStats{
		1: {
			Name:       "cycle-rule",
			From:       time.Now().Add(-24 * time.Hour),
			To:         time.Now().Add(24 * time.Hour),
			Max:        1024 * 1024 * 1024,
			Min:        0,
			ServerName: map[uint64]string{1: "public-node", 2: "hidden-node"},
			Transfer:   map[uint64]uint64{1: 1024, 2: 2048},
			NextUpdate: map[uint64]time.Time{1: time.Now().Add(time.Minute), 2: time.Now().Add(time.Minute)},
		},
	}

	verifySSL := true
	if err := db.Create(&model.Notification{
		Name:           "tg-bot",
		Tag:            "ops",
		Type:           1,
		TelegramToken:  "123456:telegram-secret-token",
		TelegramChatID: "-100123",
		SMTPPassword:   "smtp-secret-pw",
		VerifySSL:      &verifySSL,
	}).Error; err != nil {
		t.Fatal(err)
	}
	enableRule := true
	if err := db.Create(&model.AlertRule{
		Name:            "cpu-high",
		Enable:          &enableRule,
		NotificationTag: "ops",
		Rules:           []model.Rule{{Type: "cpu", Max: 90, Duration: 10}},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.AlertRule{
		Name:            "sub-exp",
		Enable:          &enableRule,
		NotificationTag: "ops",
		Rules:           []model.Rule{{Type: model.RuleTypeSubscriptionExpiration, Max: 7}},
	}).Error; err != nil {
		t.Fatal(err)
	}
	enableV4 := true
	if err := db.Create(&model.DDNSProfile{
		Name:       "home-ddns",
		EnableIPv4: &enableV4,
		Provider:   model.ProviderDummy,
		DomainsRaw: "home.example.com",
		MaxRetries: 3,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.NAT{
		Name:     "ssh-nat",
		ServerID: 1,
		Host:     "127.0.0.1:22",
		Domain:   "ssh.example.com",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Cron{
		Name:      "cleanup",
		Scheduler: "0 0 * * * *",
		Command:   "echo ok",
		ServersRaw: "[1]",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Subscription{
		Name:      "manual-vps",
		Group:     "Prod",
		Price:     "12",
		PriceUnit: "month",
		Currency:  "USD",
		EndDate:   time.Now().Add(48 * time.Hour),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.AuditLog{
		Type:   audit.TypeConfig,
		Action: "Settings updated",
		Detail: "test detail",
		IP:     "127.0.0.1",
	}).Error; err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if singleton.ServiceSentinelShared != nil {
			_ = singleton.ServiceSentinelShared.Shutdown()
		}
		audit.Init(nil)
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
		singleton.DB = prevDB
		singleton.Conf = prevConf
		singleton.Loc = prevLoc
		singleton.Cache = prevCache
		singleton.Cron = prevCron
		singleton.Localizer = prevLocalizer
		singleton.ServiceSentinelShared = prevSentinel
		singleton.ServerList = prevServerList
		singleton.SortedServerList = prevSortedList
		singleton.SortedServerListForGuest = prevSortedGuest
		singleton.ApiTokenList = prevApiTokenList
		singleton.UserIDToApiTokenList = prevUserTokens
		singleton.AlertsCycleTransferStatsStore = prevCycleStore
	})

	handler := ServeWeb(0).Handler
	return handler, adminPlainToken, nonSuperPlainToken, apiPlainToken
}

func doJSONReq(t *testing.T, handler http.Handler, method, path, cookieToken, apiToken string) (int, map[string]any, string) {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if cookieToken != "" {
		req.AddCookie(&http.Cookie{Name: singleton.Conf.Site.CookieName, Value: cookieToken})
	}
	if apiToken != "" {
		req.Header.Set("Authorization", apiToken)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	body := rec.Body.String()
	var parsed map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &parsed)
	return rec.Code, parsed, body
}

// readWSFrames 连上 /ws 读 n 条消息。cookieToken 为空时按游客连接。
func readWSFrames(t *testing.T, handler http.Handler, cookieToken string, n int) []string {
	t.Helper()
	srv := httptest.NewServer(handler)
	defer srv.Close()
	header := http.Header{}
	if cookieToken != "" {
		header.Set("Cookie", singleton.Conf.Site.CookieName+"="+cookieToken)
	}
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", header)
	if err != nil {
		t.Fatalf("dial /ws: %v", err)
	}
	defer conn.Close()
	frames := make([]string, 0, n)
	for len(frames) < n {
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		_, msg, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read /ws: %v", err)
		}
		frames = append(frames, string(msg))
	}
	return frames
}

func TestLanguageAndPublicBootstrapAPIs(t *testing.T) {
	handler, adminTok, _, _ := setupSeparationTestApp(t)

	code, catalog, _ := doJSONReq(t, handler, http.MethodGet, "/api/language", "", "")
	if code != http.StatusOK || catalog["code"] != float64(200) {
		t.Fatalf("GET /api/language = %d %v", code, catalog)
	}
	res := catalog["result"].(map[string]any)
	if res["site"] != "zh-CN" {
		t.Fatalf("site language = %v", res["site"])
	}
	langs := res["languages"].([]any)
	if len(langs) < 4 {
		t.Fatalf("expected >= 4 languages, got %d", len(langs))
	}

	code, langFile, _ := doJSONReq(t, handler, http.MethodGet, "/api/language/en-US", "", "")
	if code != http.StatusOK || langFile["code"] != float64(200) {
		t.Fatalf("GET /api/language/en-US = %d %v", code, langFile)
	}
	msgs := langFile["result"].(map[string]any)["messages"].(map[string]any)
	if msgs["Home"].(map[string]any)["other"] == "" {
		t.Fatalf("missing Home message in en-US")
	}

	code, badLang, _ := doJSONReq(t, handler, http.MethodGet, "/api/language/xx-YY", "", "")
	if code != http.StatusNotFound || badLang["code"] != float64(404) {
		t.Fatalf("expected HTTP 404 for unknown language, got %d %v", code, badLang)
	}

	// Guest bootstrap
	_, guestBoot, _ := doJSONReq(t, handler, http.MethodGet, "/api/public/bootstrap", "", "")
	guestRes := guestBoot["result"].(map[string]any)
	if guestRes["brand"] != "BEACON-TEST" || guestRes["admin"] != nil {
		t.Fatalf("unexpected guest bootstrap: %v", guestRes)
	}

	// Admin bootstrap
	_, adminBoot, _ := doJSONReq(t, handler, http.MethodGet, "/api/public/bootstrap", adminTok, "")
	adminRes := adminBoot["result"].(map[string]any)
	adminInfo, ok := adminRes["admin"].(map[string]any)
	if !ok || adminInfo["name"] != "Admin User" {
		t.Fatalf("expected admin in bootstrap, got %v", adminRes)
	}

	// Public login info
	_, loginInfo, _ := doJSONReq(t, handler, http.MethodGet, "/api/public/login", "", "")
	loginRes := loginInfo["result"].(map[string]any)
	if loginRes["passwordEnabled"] != true || loginRes["oauthEnabled"] != true {
		t.Fatalf("unexpected public login flags: %v", loginRes)
	}
}

func TestFrontAPIsFilterHiddenServersAndSecrets(t *testing.T) {
	handler, adminTok, _, _ := setupSeparationTestApp(t)

	// Guest /ws: only public-node, no Secret; first frame carries PublicNote, later frames do not
	guestFrames := readWSFrames(t, handler, "", 2)
	if !strings.Contains(guestFrames[0], "public-node") || strings.Contains(guestFrames[0], "hidden-node") {
		t.Fatalf("guest ws first frame = %s", guestFrames[0])
	}
	if strings.Contains(guestFrames[0], "pub-agent-secret") {
		t.Fatalf("guest ws leaked agent secret: %s", guestFrames[0])
	}
	if !strings.Contains(guestFrames[0], "planDataMod") {
		t.Fatalf("guest ws first frame missing PublicNote: %s", guestFrames[0])
	}
	if strings.Contains(guestFrames[1], "planDataMod") {
		t.Fatalf("guest ws later frame still carries PublicNote: %s", guestFrames[1])
	}

	// Admin /ws: sees both, still no Secret
	adminFrames := readWSFrames(t, handler, adminTok, 1)
	var adminStat struct {
		Servers []map[string]any `json:"servers"`
	}
	if err := json.Unmarshal([]byte(adminFrames[0]), &adminStat); err != nil {
		t.Fatal(err)
	}
	if len(adminStat.Servers) != 2 {
		t.Fatalf("admin ws servers count = %d", len(adminStat.Servers))
	}
	if strings.Contains(adminFrames[0], "priv-agent-secret") {
		t.Fatalf("admin ws leaked agent secret")
	}

	// /api/front/servers 已移除，首页改用 /ws 第一条消息
	if _, body, _ := doJSONReq(t, handler, http.MethodGet, "/api/front/servers", "", ""); body["code"] == float64(200) {
		t.Fatalf("/api/front/servers should be gone, got %v", body)
	}

	// Guest service: monitor Target stripped, hidden-node stripped from cycle stats
	_, guestSvc, guestSvcRaw := doJSONReq(t, handler, http.MethodGet, "/api/front/service", "", "")
	if strings.Contains(guestSvcRaw, "internal.secret") {
		t.Fatalf("service API leaked monitor Target: %s", guestSvcRaw)
	}
	if strings.Contains(guestSvcRaw, "hidden-node") {
		t.Fatalf("guest service cycle leaked hidden-node: %s", guestSvcRaw)
	}
	if len(guestSvc["result"].(map[string]any)["rows"].([]any)) != 1 {
		t.Fatalf("expected 1 service row")
	}

	// Admin service: sees hidden-node in cycle stats
	_, _, adminSvcRaw := doJSONReq(t, handler, http.MethodGet, "/api/front/service", adminTok, "")
	if !strings.Contains(adminSvcRaw, "hidden-node") {
		t.Fatalf("admin service cycle missing hidden-node: %s", adminSvcRaw)
	}

	// Guest network: cannot access hidden server id 2
	netStatus, guestNetHidden, _ := doJSONReq(t, handler, http.MethodGet, "/api/front/network/2", "", "")
	if netStatus != http.StatusNotFound || guestNetHidden["code"] != float64(404) {
		t.Fatalf("expected HTTP 404 for guest /api/front/network/2, got %d %v", netStatus, guestNetHidden)
	}

	// Guest network default: sees only public-node
	_, guestNet, _ := doJSONReq(t, handler, http.MethodGet, "/api/front/network", "", "")
	gNetServers := guestNet["result"].(map[string]any)["servers"].([]any)
	if len(gNetServers) != 1 || gNetServers[0].(map[string]any)["Name"] != "public-node" {
		t.Fatalf("guest network servers = %v", gNetServers)
	}

	// Admin network/2: succeeds
	_, adminNet2, _ := doJSONReq(t, handler, http.MethodGet, "/api/front/network/2", adminTok, "")
	if adminNet2["code"] != float64(200) {
		t.Fatalf("admin /api/front/network/2 = %v", adminNet2)
	}
}

func TestAdminAPIsAuthGatesAndDataMasking(t *testing.T) {
	handler, adminTok, nonSuperTok, apiTok := setupSeparationTestApp(t)

	adminEndpoints := []string{
		"/api/admin/install",
		"/api/admin/servers",
		"/api/admin/monitors",
		"/api/admin/crons",
		"/api/admin/notifications",
		"/api/admin/ddns",
		"/api/admin/nat",
		"/api/admin/settings",
	}

	for _, path := range adminEndpoints {
		if status, body, _ := doJSONReq(t, handler, http.MethodGet, path, "", ""); status != http.StatusUnauthorized || body["code"] != float64(401) {
			t.Fatalf("guest %s expected HTTP 401, got %d %v", path, status, body)
		}
		if status, body, _ := doJSONReq(t, handler, http.MethodGet, path, "", apiTok); status != http.StatusUnauthorized || body["code"] != float64(401) {
			t.Fatalf("api token %s expected HTTP 401, got %d %v", path, status, body)
		}
		if status, body, _ := doJSONReq(t, handler, http.MethodGet, path, nonSuperTok, ""); status != http.StatusForbidden || body["code"] != float64(403) {
			t.Fatalf("non-superadmin %s expected HTTP 403, got %d %v", path, status, body)
		}
	}

	// 日志和 Token 页改用已有的 /api/log、/api/token，权限要和 /api/admin/* 一致
	for _, path := range []string{"/api/log", "/api/token"} {
		if status, body, _ := doJSONReq(t, handler, http.MethodGet, path, "", ""); status != http.StatusUnauthorized || body["code"] != float64(401) {
			t.Fatalf("guest %s expected HTTP 401, got %d %v", path, status, body)
		}
		if status, body, _ := doJSONReq(t, handler, http.MethodGet, path, "", apiTok); status != http.StatusUnauthorized || body["code"] != float64(401) {
			t.Fatalf("api token %s expected HTTP 401, got %d %v", path, status, body)
		}
		if status, body, _ := doJSONReq(t, handler, http.MethodGet, path, nonSuperTok, ""); status != http.StatusForbidden || body["code"] != float64(403) {
			t.Fatalf("non-superadmin %s expected HTTP 403, got %d %v", path, status, body)
		}
	}
	_, logResp, _ := doJSONReq(t, handler, http.MethodGet, "/api/log?type=config&page=1&limit=20", adminTok, "")
	if logResp["code"] != float64(200) || len(logResp["result"].(map[string]any)["logs"].([]any)) != 1 {
		t.Fatalf("/api/log = %v", logResp)
	}

	// Subscriptions disabled => 404 even for superadmin
	subStatus, subDisabled, _ := doJSONReq(t, handler, http.MethodGet, "/api/admin/subscriptions", adminTok, "")
	if subStatus != http.StatusNotFound || subDisabled["code"] != float64(404) {
		t.Fatalf("expected HTTP 404 when EnableSubscription=false, got %d %v", subStatus, subDisabled)
	}

	// Enable subscriptions + sync
	singleton.Conf.EnableSubscription = true
	singleton.Conf.SyncServerSubscription = true
	_, subEnabled, _ := doJSONReq(t, handler, http.MethodGet, "/api/admin/subscriptions", adminTok, "")
	if subEnabled["code"] != float64(200) {
		t.Fatalf("expected 200 when EnableSubscription=true, got %v", subEnabled)
	}
	subRows := subEnabled["result"].(map[string]any)["subscriptions"].([]any)
	if len(subRows) != 3 { // 2 servers synced + 1 manual
		t.Fatalf("expected 3 subscription rows, got %d", len(subRows))
	}

	// Notifications mask TelegramToken & SMTPPassword and hide subscription rule unless enabled
	_, notifResp, notifRaw := doJSONReq(t, handler, http.MethodGet, "/api/admin/notifications", adminTok, "")
	if strings.Contains(notifRaw, "123456:telegram-secret-token") || strings.Contains(notifRaw, "smtp-secret-pw") {
		t.Fatalf("notifications leaked secret token/password: %s", notifRaw)
	}
	notifRes := notifResp["result"].(map[string]any)
	if len(notifRes["notifications"].([]any)) != 1 || len(notifRes["alertRules"].([]any)) != 1 || len(notifRes["subscriptionExpirationRules"].([]any)) != 1 {
		t.Fatalf("unexpected notification payload counts: %v", notifRes)
	}

	// Settings omit raw admin password, currency key, oauth client secret
	_, settingsResp, settingsRaw := doJSONReq(t, handler, http.MethodGet, "/api/admin/settings", adminTok, "")
	if strings.Contains(settingsRaw, "hashed-admin-pw") || strings.Contains(settingsRaw, "secret-currency-key") || strings.Contains(settingsRaw, "oauth-secret-xyz") {
		t.Fatalf("settings API leaked sensitive secrets: %s", settingsRaw)
	}
	sRes := settingsResp["result"].(map[string]any)
	if sRes["hasAdminPassword"] != true || sRes["hasCurrencyAPIKey"] != true {
		t.Fatalf("missing password/key presence flags: %v", sRes)
	}

	// Non-empty DDNS, NAT, Cron, Tokens, Logs
	for _, tc := range []struct {
		path string
		key  string
	}{
		{"/api/admin/ddns", "ddns"},
		{"/api/admin/nat", "nat"},
		{"/api/admin/crons", "crons"},
	} {
		_, resp, _ := doJSONReq(t, handler, http.MethodGet, tc.path, adminTok, "")
		if resp["code"] != float64(200) {
			t.Fatalf("%s returned non-200: %v", tc.path, resp)
		}
		items := resp["result"].(map[string]any)[tc.key].([]any)
		if len(items) != 1 {
			t.Fatalf("%s expected 1 item under %q, got %v", tc.path, tc.key, items)
		}
	}
}

func TestTwoFactorGrantPageShellWithoutBusinessLeak(t *testing.T) {
	handler, adminTok, _, _ := setupSeparationTestApp(t)
	singleton.Conf.Site.TwoFactorSecret = "JBSWY3DPEHPK3PXP"
	mygin.ResetTwoFactorGrants()

	// Get CSRF token first via /authinfo
	csrfReq := httptest.NewRequest(http.MethodGet, "/authinfo", nil)
	csrfRec := httptest.NewRecorder()
	handler.ServeHTTP(csrfRec, csrfReq)
	var csrfCookie *http.Cookie
	for _, ck := range csrfRec.Result().Cookies() {
		if ck.Name == mygin.CSRFCookieName {
			csrfCookie = ck
		}
	}
	if csrfCookie == nil {
		t.Fatal("expected CSRF cookie from /authinfo")
	}

	form := strings.NewReader("ID=1")
	req := httptest.NewRequest(http.MethodPost, "/terminal", form)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-Token", csrfCookie.Value)
	req.AddCookie(csrfCookie)
	req.AddCookie(&http.Cookie{Name: singleton.Conf.Site.CookieName, Value: adminTok})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `id="twoFactorGrantResubmitForm"`) || !strings.Contains(body, `action="/terminal"`) {
		t.Fatalf("expected 2FA grant resubmit form, status=%d body=%s", rec.Code, body)
	}
	if strings.Contains(body, "public-node") || strings.Contains(body, "pub-agent-secret") {
		t.Fatalf("2FA grant shell leaked server business data")
	}
}

func TestCompatAPIAndTemplateNoRouteRemoved(t *testing.T) {
	handler, adminTok, _, apiTok := setupSeparationTestApp(t)

	// 兼容层的路由都已移除，包括只用于兼容的 /dashboard 跳转
	for _, path := range []string{
		"/api/v1/setting",
		"/api/v1/profile",
		"/api/v1/server-group",
		"/api/v1/service",
		"/api/v1/server",
		"/api/v1/notification",
		"/api/v1/alert-rule",
		"/api/v1/refresh-token",
		"/dashboard",
	} {
		if code, _, _ := doJSONReq(t, handler, http.MethodGet, path, adminTok, ""); code != http.StatusNotFound {
			t.Fatalf("%s expected 404, got %d", path, code)
		}
	}
	if code, _, _ := doJSONReq(t, handler, http.MethodPost, "/api/v1/login", "", ""); code == http.StatusOK {
		t.Fatalf("/api/v1/login should be gone")
	}

	// 未匹配的页面始终走 404 页，不再交给前台主题
	code, _, body := doJSONReq(t, handler, http.MethodGet, "/no-such-page", "", "")
	if code != http.StatusNotFound || strings.Contains(body, "beacon-service-rows") {
		t.Fatalf("unknown page = %d %.200s", code, body)
	}

	// 原有 v1 接口保留，API Token 只接受 `Authorization: <Key>`
	if _, body, _ := doJSONReq(t, handler, http.MethodGet, "/api/v1/server/list", "", apiTok); body["code"] != float64(0) {
		t.Fatalf("/api/v1/server/list with API token = %v", body)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/server/list", nil)
	req.Header.Set("Authorization", "Bearer "+apiTok)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	var bearer map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &bearer)
	if rec.Code != http.StatusUnauthorized || bearer["code"] != float64(401) {
		t.Fatalf("Bearer API token should be rejected with HTTP 401, got %d %s", rec.Code, rec.Body.String())
	}
	if _, body, _ := doJSONReq(t, handler, http.MethodGet, "/api/v1/monitor/1", "", ""); body["code"] != float64(0) {
		t.Fatalf("/api/v1/monitor/1 = %v", body)
	}

	// 会话只认 Cookie，不再从 Authorization 头读取
	if status, body, _ := doJSONReq(t, handler, http.MethodGet, "/api/admin/settings", "", adminTok); status != http.StatusUnauthorized || body["code"] != float64(401) {
		t.Fatalf("session token in Authorization header should be rejected with HTTP 401, got %d %v", status, body)
	}
}

func TestMonitorDisabledToggle(t *testing.T) {
	handler, adminTok, _, _ := setupSeparationTestApp(t)

	csrfReq := httptest.NewRequest(http.MethodGet, "/authinfo", nil)
	csrfRec := httptest.NewRecorder()
	handler.ServeHTTP(csrfRec, csrfReq)
	var csrfCookie *http.Cookie
	for _, ck := range csrfRec.Result().Cookies() {
		if ck.Name == mygin.CSRFCookieName {
			csrfCookie = ck
		}
	}
	if csrfCookie == nil {
		t.Fatal("expected CSRF cookie from /authinfo")
	}

	postMonitor := func(payload string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/monitor", strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrfCookie.Value)
		req.AddCookie(csrfCookie)
		req.AddCookie(&http.Cookie{Name: singleton.Conf.Site.CookieName, Value: adminTok})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		var resp map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		if rec.Code != http.StatusOK || resp["code"] != float64(200) {
			t.Fatalf("POST /api/monitor = %d %s", rec.Code, rec.Body.String())
		}
	}

	// 初始启用时前台服务页包含该监控
	_, frontBefore, _ := doJSONReq(t, handler, http.MethodGet, "/api/front/service", "", "")
	if len(frontBefore["result"].(map[string]any)["services"].(map[string]any)) != 1 {
		t.Fatalf("expected 1 enabled service before disable, got %v", frontBefore)
	}

	// 停用监控
	postMonitor(`{"ID":1,"Name":"web-check","Target":"https://internal.secret/health","Type":1,"Cover":0,"Duration":30,"SkipServersRaw":"[]","FailTriggerTasksRaw":"[]","RecoverTriggerTasksRaw":"[]","EnableShowInService":"on","Enabled":"off"}`)

	_, frontDisabled, _ := doJSONReq(t, handler, http.MethodGet, "/api/front/service", "", "")
	if len(frontDisabled["result"].(map[string]any)["services"].(map[string]any)) != 0 {
		t.Fatalf("disabled monitor should not appear in /api/front/service: %v", frontDisabled)
	}
	_, adminMonitors, _ := doJSONReq(t, handler, http.MethodGet, "/api/admin/monitors", adminTok, "")
	monitors := adminMonitors["result"].(map[string]any)["monitors"].([]any)
	if monitors[0].(map[string]any)["Disabled"] != true {
		t.Fatalf("expected Disabled=true in /api/admin/monitors, got %v", monitors[0])
	}
	if got := singleton.ServiceSentinelShared.Monitors(); len(got) != 1 || !got[0].Disabled || got[0].CronJobID != 0 {
		t.Fatalf("disabled monitor should not be scheduled: %+v", got[0])
	}

	// 历史延迟数据照常返回
	_, histBody, _ := doJSONReq(t, handler, http.MethodGet, "/api/v1/monitor/1", "", "")
	if histResult, _ := histBody["result"].([]any); len(histResult) == 0 {
		t.Fatalf("disabled monitor history should still be returned: %v", histBody)
	}

	// 旧客户端省略 Enabled 字段编辑时保留数据库中的停用状态
	postMonitor(`{"ID":1,"Name":"web-check-renamed","Target":"https://internal.secret/health","Type":1,"Cover":0,"Duration":30,"SkipServersRaw":"[]","FailTriggerTasksRaw":"[]","RecoverTriggerTasksRaw":"[]","EnableShowInService":"on"}`)
	if got := singleton.ServiceSentinelShared.Monitors(); len(got) != 1 || !got[0].Disabled || got[0].CronJobID != 0 || got[0].Name != "web-check-renamed" {
		t.Fatalf("omitting Enabled should preserve Disabled=true: %+v", got[0])
	}

	// 重新启用后恢复调度与前台展示
	postMonitor(`{"ID":1,"Name":"web-check-renamed","Target":"https://internal.secret/health","Type":1,"Cover":0,"Duration":30,"SkipServersRaw":"[]","FailTriggerTasksRaw":"[]","RecoverTriggerTasksRaw":"[]","EnableShowInService":"on","Enabled":"on"}`)
	if got := singleton.ServiceSentinelShared.Monitors(); len(got) != 1 || got[0].Disabled || got[0].CronJobID == 0 {
		t.Fatalf("re-enabled monitor should be scheduled: %+v", got[0])
	}
	_, frontReenabled, _ := doJSONReq(t, handler, http.MethodGet, "/api/front/service", "", "")
	if len(frontReenabled["result"].(map[string]any)["services"].(map[string]any)) != 1 {
		t.Fatalf("re-enabled monitor should appear in /api/front/service: %v", frontReenabled)
	}
}

func assertEnglishOnly(t *testing.T, label, text string) {
	t.Helper()
	if strings.TrimSpace(text) == "" {
		t.Fatalf("%s: expected non-empty error message", label)
	}
	for _, r := range text {
		if r > 127 {
			t.Fatalf("%s: expected English-only error message, got %q", label, text)
		}
	}
}

func TestErrorResponsesUseEnglishAndHTTPStatusCodes(t *testing.T) {
	handler, adminTok, nonSuperTok, _ := setupSeparationTestApp(t)

	csrfReq := httptest.NewRequest(http.MethodGet, "/authinfo", nil)
	csrfRec := httptest.NewRecorder()
	handler.ServeHTTP(csrfRec, csrfReq)
	var csrfCookie *http.Cookie
	for _, ck := range csrfRec.Result().Cookies() {
		if ck.Name == mygin.CSRFCookieName {
			csrfCookie = ck
		}
	}
	if csrfCookie == nil {
		t.Fatal("expected CSRF cookie from /authinfo")
	}

	// Unauthenticated API -> HTTP 401
	status, body, _ := doJSONReq(t, handler, http.MethodGet, "/api/admin/servers", "", "")
	if status != http.StatusUnauthorized || body["code"] != float64(http.StatusUnauthorized) {
		t.Fatalf("unauthenticated /api/admin/servers = %d %v", status, body)
	}
	assertEnglishOnly(t, "unauthenticated /api/admin/servers", body["message"].(string))

	// Non-superadmin -> HTTP 403
	status, body, _ = doJSONReq(t, handler, http.MethodGet, "/api/admin/servers", nonSuperTok, "")
	if status != http.StatusForbidden || body["code"] != float64(http.StatusForbidden) {
		t.Fatalf("non-superadmin /api/admin/servers = %d %v", status, body)
	}
	assertEnglishOnly(t, "non-superadmin /api/admin/servers", body["message"].(string))

	// Unknown /api/* route -> JSON HTTP 404
	status, body, _ = doJSONReq(t, handler, http.MethodGet, "/api/no-such-endpoint", adminTok, "")
	if status != http.StatusNotFound || body["code"] != float64(http.StatusNotFound) {
		t.Fatalf("unknown /api/no-such-endpoint = %d %v", status, body)
	}
	assertEnglishOnly(t, "unknown /api/no-such-endpoint", body["message"].(string))

	// Bad request payload -> HTTP 400
	badReq := httptest.NewRequest(http.MethodPost, "/api/server", strings.NewReader("{invalid"))
	badReq.Header.Set("Content-Type", "application/json")
	badReq.Header.Set("X-CSRF-Token", csrfCookie.Value)
	badReq.AddCookie(csrfCookie)
	badReq.AddCookie(&http.Cookie{Name: singleton.Conf.Site.CookieName, Value: adminTok})
	badRec := httptest.NewRecorder()
	handler.ServeHTTP(badRec, badReq)
	var badBody map[string]any
	_ = json.Unmarshal(badRec.Body.Bytes(), &badBody)
	if badRec.Code != http.StatusBadRequest || badBody["code"] != float64(http.StatusBadRequest) {
		t.Fatalf("invalid JSON POST /api/server = %d %s", badRec.Code, badRec.Body.String())
	}
	assertEnglishOnly(t, "invalid JSON POST /api/server", badBody["message"].(string))

	// Two-factor grant required -> HTTP 428
	singleton.Conf.Site.TwoFactorSecret = "JBSWY3DPEHPK3PXP"
	mygin.ResetTwoFactorGrants()
	cronReq := httptest.NewRequest(http.MethodPost, "/api/cron", strings.NewReader("{}"))
	cronReq.Header.Set("Content-Type", "application/json")
	cronReq.Header.Set("X-CSRF-Token", csrfCookie.Value)
	cronReq.AddCookie(csrfCookie)
	cronReq.AddCookie(&http.Cookie{Name: singleton.Conf.Site.CookieName, Value: adminTok})
	cronRec := httptest.NewRecorder()
	handler.ServeHTTP(cronRec, cronReq)
	var cronBody map[string]any
	_ = json.Unmarshal(cronRec.Body.Bytes(), &cronBody)
	if cronRec.Code != http.StatusPreconditionRequired || cronBody["code"] != float64(http.StatusPreconditionRequired) {
		t.Fatalf("ungranted POST /api/cron = %d %s", cronRec.Code, cronRec.Body.String())
	}
	assertEnglishOnly(t, "ungranted POST /api/cron", cronBody["message"].(string))

	// View password required on API -> HTTP 401
	singleton.Conf.Site.ViewPassword = "secret-view-pw"
	status, body, _ = doJSONReq(t, handler, http.MethodGet, "/api/front/service", "", "")
	if status != http.StatusUnauthorized || body["code"] != float64(http.StatusUnauthorized) {
		t.Fatalf("view-password protected /api/front/service = %d %v", status, body)
	}
	assertEnglishOnly(t, "view-password protected /api/front/service", body["message"].(string))
}

func TestServerBillingAPIAndFrontSubscriptionsPage(t *testing.T) {
	handler, adminTok, _, _ := setupSeparationTestApp(t)

	// Acquire CSRF cookie
	initRec := httptest.NewRecorder()
	initReq := httptest.NewRequest(http.MethodGet, "/api/public/bootstrap", nil)
	handler.ServeHTTP(initRec, initReq)
	var csrfCookie *http.Cookie
	for _, c := range initRec.Result().Cookies() {
		if c.Name == "beacon-csrf" {
			csrfCookie = c
		}
	}
	if csrfCookie == nil {
		t.Fatalf("missing beacon-csrf cookie")
	}

	// Update server billing via POST /api/server/billing
	billingPayload := `{"ID":1,"StartDate":"2026-01-01","EndDate":"2027-01-01","Price":"19.99","PriceUnit":"年","Currency":"USD","Link":"example.com/vps","AutoRenewal":"on"}`
	req := httptest.NewRequest(http.MethodPost, "/api/server/billing", strings.NewReader(billingPayload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrfCookie.Value)
	req.AddCookie(csrfCookie)
	req.AddCookie(&http.Cookie{Name: singleton.Conf.Site.CookieName, Value: adminTok})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/server/billing = %d %s", rec.Code, rec.Body.String())
	}

	var updated model.Server
	if err := singleton.DB.First(&updated, 1).Error; err != nil {
		t.Fatalf("load updated server: %v", err)
	}
	if updated.Price != "19.99" || updated.Currency != "USD" || updated.PriceUnit != "年" || !updated.AutoRenewal {
		t.Fatalf("unexpected billing fields: %+v", updated)
	}
	if updated.StartDate.Format("2006-01-02") != "2026-01-01" || updated.EndDate.Format("2006-01-02") != "2027-01-01" {
		t.Fatalf("unexpected billing dates: start=%v end=%v", updated.StartDate, updated.EndDate)
	}
	if updated.Link != "https://example.com/vps" {
		t.Fatalf("unexpected normalized link: %q", updated.Link)
	}
	if !strings.Contains(updated.PublicNote, "planDataMod") {
		t.Fatalf("PublicNote planDataMod should be preserved, got %q", updated.PublicNote)
	}

	// Editing server basic info via POST /api/server must preserve billing fields
	editPayload := `{"id":1,"name":"public-node-renamed","Tag":"lab","DisplayIndex":0,"secret":"pub-agent-secret","Note":"admin note","PublicNote":"{\"planDataMod\":{\"bandwidth\":\"2Gbps\"}}","Link":"https://example.com/vps","DDNSProfilesRaw":"[]"}`
	editReq := httptest.NewRequest(http.MethodPost, "/api/server", strings.NewReader(editPayload))
	editReq.Header.Set("Content-Type", "application/json")
	editReq.Header.Set("X-CSRF-Token", csrfCookie.Value)
	editReq.AddCookie(csrfCookie)
	editReq.AddCookie(&http.Cookie{Name: singleton.Conf.Site.CookieName, Value: adminTok})
	editRec := httptest.NewRecorder()
	handler.ServeHTTP(editRec, editReq)
	if editRec.Code != http.StatusOK {
		t.Fatalf("POST /api/server = %d %s", editRec.Code, editRec.Body.String())
	}
	var afterEdit model.Server
	if err := singleton.DB.First(&afterEdit, 1).Error; err != nil {
		t.Fatalf("load server after edit: %v", err)
	}
	if afterEdit.Price != "19.99" || afterEdit.Currency != "USD" || afterEdit.PriceUnit != "年" || !afterEdit.AutoRenewal {
		t.Fatalf("billing fields were lost after POST /api/server: %+v", afterEdit)
	}

	// GET /subscriptions: unauthenticated -> 401
	singleton.Conf.EnableSubscription = true
	singleton.Conf.Site.Theme = "server-status"
	guestRec := httptest.NewRecorder()
	handler.ServeHTTP(guestRec, httptest.NewRequest(http.MethodGet, "/subscriptions", nil))
	if guestRec.Code != http.StatusUnauthorized {
		t.Fatalf("guest GET /subscriptions = %d, want 401", guestRec.Code)
	}

	// GET /subscriptions: authenticated admin -> 200 read-only page
	adminReq := httptest.NewRequest(http.MethodGet, "/subscriptions", nil)
	adminReq.AddCookie(&http.Cookie{Name: singleton.Conf.Site.CookieName, Value: adminTok})
	adminRec := httptest.NewRecorder()
	handler.ServeHTTP(adminRec, adminReq)
	if adminRec.Code != http.StatusOK {
		t.Fatalf("admin GET /subscriptions = %d", adminRec.Code)
	}
	html := adminRec.Body.String()
	if !strings.Contains(html, "/api/admin/subscriptions") || strings.Contains(html, "addOrEditSubscription") {
		t.Fatalf("unexpected /subscriptions HTML")
	}

	// GET /subscriptions: disabled -> 404
	singleton.Conf.EnableSubscription = false
	disabledRec := httptest.NewRecorder()
	handler.ServeHTTP(disabledRec, adminReq)
	if disabledRec.Code != http.StatusNotFound {
		t.Fatalf("disabled GET /subscriptions = %d, want 404", disabledRec.Code)
	}

	// Empty monitor histories: /network and /api/front/network return HTTP 200 with empty list (no 404 error page)
	if err := singleton.DB.Where("1 = 1").Delete(&model.MonitorHistory{}).Error; err != nil {
		t.Fatalf("clear monitor histories: %v", err)
	}
	netPageRec := httptest.NewRecorder()
	handler.ServeHTTP(netPageRec, httptest.NewRequest(http.MethodGet, "/network", nil))
	if netPageRec.Code != http.StatusOK {
		t.Fatalf("empty GET /network = %d, want 200", netPageRec.Code)
	}
	netAPIStatus, netAPIBody, _ := doJSONReq(t, handler, http.MethodGet, "/api/front/network", "", "")
	if netAPIStatus != http.StatusOK || netAPIBody["code"] != float64(http.StatusOK) {
		t.Fatalf("empty GET /api/front/network = %d %v", netAPIStatus, netAPIBody)
	}
}

func TestPasskeyRestrictedToLoginAndGrant(t *testing.T) {
	handler, adminTok, _, _ := setupSeparationTestApp(t)
	singleton.Conf.Site.TwoFactorSecret = "JBSWY3DPEHPK3PXP"
	mygin.ResetTwoFactorGrants()

	// Seed a passkey so PasskeyEnabled() is true
	if err := singleton.DB.Create(&model.Passkey{
		Name:         "test-key",
		UserLogin:    "admin",
		UserHandle:   "dGVzdGhhbmRsZQ",
		CredentialID: "dGVzdGNyZWQ",
		RPID:         "example.com",
		Credential:   `{}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	singleton.RefreshPasskeyCount()
	t.Cleanup(func() {
		singleton.DB.Unscoped().Where("1 = 1").Delete(&model.Passkey{})
		singleton.RefreshPasskeyCount()
	})

	csrfReq := httptest.NewRequest(http.MethodGet, "/authinfo", nil)
	csrfRec := httptest.NewRecorder()
	handler.ServeHTTP(csrfRec, csrfReq)
	var csrfCookie *http.Cookie
	for _, ck := range csrfRec.Result().Cookies() {
		if ck.Name == mygin.CSRFCookieName {
			csrfCookie = ck
		}
	}
	if csrfCookie == nil {
		t.Fatal("expected CSRF cookie from /authinfo")
	}

	postReq := func(path, contentType, body string, withAdmin bool) (int, map[string]any) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("X-CSRF-Token", csrfCookie.Value)
		req.AddCookie(csrfCookie)
		if withAdmin {
			req.AddCookie(&http.Cookie{Name: singleton.Conf.Site.CookieName, Value: adminTok})
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		var parsed map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &parsed)
		return rec.Code, parsed
	}

	// 1. /passkeyinfo rejects ticket-based login 2FA with HTTP 400 English JSON error
	status, body := postReq("/passkeyinfo", "application/json", `{"ticket":"dummy-ticket"}`, false)
	if status != http.StatusBadRequest || body["code"] != float64(http.StatusBadRequest) {
		t.Fatalf("POST /passkeyinfo with ticket = %d %v", status, body)
	}
	assertEnglishOnly(t, "POST /passkeyinfo with ticket", body["message"].(string))

	// 2. /auth/passkey rejects form-based login 2FA with HTTP 400 English JSON error
	status, body = postReq("/auth/passkey", "application/x-www-form-urlencoded", "ticket=dummy&passkey=fake", false)
	if status != http.StatusBadRequest || body["code"] != float64(http.StatusBadRequest) {
		t.Fatalf("POST /auth/passkey form = %d %v", status, body)
	}
	assertEnglishOnly(t, "POST /auth/passkey form", body["message"].(string))

	// 3. /passkeyinfo rejects passwordless login when password login is disabled (HTTP 403)
	prevDisablePwd := singleton.Conf.Site.DisablePasswordLogin
	singleton.Conf.Site.DisablePasswordLogin = true
	status, body = postReq("/passkeyinfo", "application/json", `{}`, false)
	singleton.Conf.Site.DisablePasswordLogin = prevDisablePwd
	if status != http.StatusForbidden || body["code"] != float64(http.StatusForbidden) {
		t.Fatalf("POST /passkeyinfo with password login disabled = %d %v", status, body)
	}
	assertEnglishOnly(t, "POST /passkeyinfo password login disabled", body["message"].(string))

	// 4. POST /api/token ignores PasskeyAssertion and requires TwoFactorCode (HTTP 400 when code is empty)
	status, body = postReq("/api/token", "application/json", `{"Note":"ci","PasskeyAssertion":"fake-assertion"}`, true)
	if status != http.StatusBadRequest || body["code"] != float64(http.StatusBadRequest) {
		t.Fatalf("POST /api/token with only PasskeyAssertion = %d %v", status, body)
	}
	assertEnglishOnly(t, "POST /api/token with only PasskeyAssertion", body["message"].(string))

	// 5. POST /api/passkey delete ignores passkey assertion and requires TOTP code (HTTP 400 when code is empty)
	var pk model.Passkey
	if err := singleton.DB.First(&pk).Error; err != nil {
		t.Fatal(err)
	}
	status, body = postReq("/api/passkey", "application/json", fmt.Sprintf(`{"operation":"delete","id":%d,"passkey":"fake-assertion"}`, pk.ID), true)
	if status != http.StatusBadRequest || body["code"] != float64(http.StatusBadRequest) {
		t.Fatalf("POST /api/passkey delete with only passkey = %d %v", status, body)
	}
	assertEnglishOnly(t, "POST /api/passkey delete with only passkey", body["message"].(string))

	// 6. POST /api/setting ignores PasskeyAssertion and requires TwoFactorCode for sensitive changes (HTTP 400 when code is empty)
	status, body = postReq("/api/setting", "application/x-www-form-urlencoded",
		"Title=BEACON-TEST&Admin=admin,other&Theme=default&DashboardTheme=default&Language=zh-CN&Password=********&PasskeyAssertion=fake-assertion", true)
	if status != http.StatusBadRequest || body["code"] != float64(http.StatusBadRequest) {
		t.Fatalf("POST /api/setting with only PasskeyAssertion = %d %v", status, body)
	}
	assertEnglishOnly(t, "POST /api/setting with only PasskeyAssertion", body["message"].(string))
}
