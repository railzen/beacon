package controller

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jinzhu/copier"
	"github.com/skip2/go-qrcode"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/net/idna"
	"gorm.io/gorm"

	"github.com/railzen/beacon/model"
	"github.com/railzen/beacon/pkg/audit"
	"github.com/railzen/beacon/pkg/geoip"
	"github.com/railzen/beacon/pkg/mygin"
	"github.com/railzen/beacon/pkg/totp"
	"github.com/railzen/beacon/pkg/utils"
	"github.com/railzen/beacon/proto"
	"github.com/railzen/beacon/resource"
	"github.com/railzen/beacon/service/singleton"
)

type memberAPI struct {
	r gin.IRouter
}

func (ma *memberAPI) serve() {
	mr := ma.r.Group("")
	mr.Use(mygin.Authorize(mygin.AuthorizeOption{
		MemberOnly: true,
		IsPage:     false,
		Msg:        "Authentication required",
		Btn:        "Login",
		Redirect:   "/login",
	}))

	mr.GET("/search-server", ma.searchServer)
	mr.GET("/search-tasks", ma.searchTask)
	mr.GET("/search-ddns", ma.searchDDNS)
	mr.POST("/server", ma.addOrEditServer)
	mr.POST("/batch-update-server-group", ma.batchUpdateServerGroup)
	mr.POST("/batch-delete-server", ma.batchDeleteServer)
	mr.POST("/update-geoip", ma.updateGeoIP)
	mr.POST("/logout", ma.logout)

	// 仅超管可访问的接口,理论上能走到这里的时候一定有权限，敏感权限多加一层校验
	wr := mr.Group("")
	wr.Use(mygin.RequireSuperAdmin())
	wr.POST("/monitor", ma.addOrEditMonitor)
	wr.POST("/server/billing", ma.updateServerBilling)
	wr.POST("/force-update", ma.forceUpdate)
	wr.POST("/alert-rule", ma.addOrEditAlertRule)
	wr.POST("/subscription", ma.addOrEditSubscription)
	wr.POST("/batch-update-subscription-group", ma.batchUpdateSubscriptionGroup)
	wr.GET("/search-subscription", ma.searchSubscription)
	wr.POST("/currency/refresh", ma.refreshCurrencyRates)
	wr.POST("/notification", ma.addOrEditNotification)
	wr.POST("/notification/verify", ma.testNotification)
	wr.POST("/ddns", ma.addOrEditDDNS)
	wr.POST("/setting", ma.updateSetting)
	wr.GET("/totp", ma.totpStatus)
	wr.POST("/totp", ma.totp)
	wr.POST("/passkey", ma.passkey)
	wr.POST("/token", ma.issueNewToken)
	wr.GET("/token", ma.getToken)
	wr.GET("/log", ma.listLogs)
	wr.DELETE("/token/:token", ma.deleteToken)
	wr.DELETE("/:model/:id", ma.delete)

	// 可直接在服务器上执行代码的操作，启用双重验证后需在二次验证授权有效期内
	gr := wr.Group("")
	gr.Use(mygin.RequireTwoFactorGrant())
	gr.POST("/cron", ma.addOrEditCron)
	gr.POST("/cron/:id/manual", ma.manualTrigger)
	gr.POST("/nat", ma.addOrEditNAT)

	// API
	v1 := ma.r.Group("v1")
	{
		apiv1 := &apiV1{v1}
		apiv1.serve()
	}
}

type apiResult struct {
	Token string `json:"token"`
	Note  string `json:"note"`
}

// getToken 获取 Token
func (ma *memberAPI) getToken(c *gin.Context) {
	u := c.MustGet(model.CtxKeyAuthorizedUser).(*model.User)
	singleton.ApiLock.RLock()
	defer singleton.ApiLock.RUnlock()

	tokenList := singleton.UserIDToApiTokenList[u.ID]
	res := make([]*apiResult, len(tokenList))
	for i, token := range tokenList {
		res[i] = &apiResult{
			Token: token,
			Note:  singleton.ApiTokenList[token].Note,
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "success",
		"result":  res,
	})
}

type TokenForm struct {
	Note             string
	TwoFactorCode    string
	PasskeyAssertion string
}

// issueNewToken 生成新的 token
func (ma *memberAPI) issueNewToken(c *gin.Context) {
	u := c.MustGet(model.CtxKeyAuthorizedUser).(*model.User)
	tf := &TokenForm{}
	err := c.ShouldBindJSON(tf)
	if err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	// API Token 是绕过登录验证的持久凭据，签发时要求动态验证码，
	// 防止被盗会话或 CSRF 借管理员浏览器签发后门凭据。
	if singleton.Conf.TwoFactorActive() {
		if !allowAuthRateLimitedCheck(c) {
			writeAPIError(c, http.StatusTooManyRequests, "Too many requests, please try again later")
			return
		}
		if message := verifySessionSecondFactor(c, tf.TwoFactorCode, tf.PasskeyAssertion); message != "" {
			audit.Record(c, audit.TypeSecurity, "API token issue failed", "invalid two-factor code")
			statusCode := http.StatusUnauthorized
			if mygin.TwoFactorGrantLocked(c) {
				statusCode = http.StatusForbidden
			} else if strings.TrimSpace(tf.TwoFactorCode) == "" && strings.TrimSpace(tf.PasskeyAssertion) == "" {
				statusCode = http.StatusBadRequest
			}
			writeAPIError(c, statusCode, message)
			return
		}
	}
	secureToken, err := utils.GenerateRandomString(32)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, fmt.Sprintf("Failed to generate token: %s", err))
		return
	}
	token := &model.ApiToken{
		UserID: u.ID,
		Token:  utils.MaskAPIToken(secureToken),
		Hash:   utils.HashAPIToken(secureToken),
		Note:   tf.Note,
	}
	if err := singleton.DB.Create(token).Error; err != nil {
		writeAPIError(c, http.StatusInternalServerError, fmt.Sprintf("Database error: %s", err))
		return
	}

	singleton.ApiLock.Lock()
	singleton.ApiTokenList[token.Token] = token
	singleton.UserIDToApiTokenList[u.ID] = append(singleton.UserIDToApiTokenList[u.ID], token.Token)
	singleton.ApiLock.Unlock()

	c.JSON(http.StatusOK, model.Response{
		Code:    http.StatusOK,
		Message: "success",
		Result: map[string]string{
			"token": secureToken,
			"note":  token.Note,
		},
	})
	audit.Record(c, audit.TypeSecurity, "API token issued", fmt.Sprintf("user: %s, note: %q", u.Login, tf.Note))
}

// deleteToken 删除 token
func (ma *memberAPI) deleteToken(c *gin.Context) {
	token := c.Param("token")
	if token == "" {
		writeAPIError(c, http.StatusBadRequest, "Token cannot be empty")
		return
	}
	singleton.ApiLock.Lock()
	defer singleton.ApiLock.Unlock()
	if _, ok := singleton.ApiTokenList[token]; !ok {
		writeAPIError(c, http.StatusNotFound, "Token not found")
		return
	}
	tokenNote := singleton.ApiTokenList[token].Note
	// 在数据库中删除该Token
	singleton.DB.Unscoped().Delete(&model.ApiToken{}, "token = ?", token)

	// 在UserIDToApiTokenList中删除该Token
	for i, t := range singleton.UserIDToApiTokenList[singleton.ApiTokenList[token].UserID] {
		if t == token {
			singleton.UserIDToApiTokenList[singleton.ApiTokenList[token].UserID] = append(singleton.UserIDToApiTokenList[singleton.ApiTokenList[token].UserID][:i], singleton.UserIDToApiTokenList[singleton.ApiTokenList[token].UserID][i+1:]...)
			break
		}
	}
	if len(singleton.UserIDToApiTokenList[singleton.ApiTokenList[token].UserID]) == 0 {
		delete(singleton.UserIDToApiTokenList, singleton.ApiTokenList[token].UserID)
	}
	// 在ApiTokenList中删除该Token
	delete(singleton.ApiTokenList, token)
	c.JSON(http.StatusOK, model.Response{
		Code:    http.StatusOK,
		Message: "success",
	})
	audit.Record(c, audit.TypeSecurity, "API token revoked", fmt.Sprintf("note: %q", tokenNote))
}

func (ma *memberAPI) delete(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	if id < 1 {
		writeAPIError(c, http.StatusBadRequest, "Invalid ID")
		return
	}

	var err error
	switch c.Param("model") {
	case "server":
		serverDetail := serverAuditLabel(id)
		err = singleton.DB.Transaction(func(tx *gorm.DB) error {
			if err := tx.Unscoped().Delete(&model.Server{}, "id = ?", id).Error; err != nil {
				return err
			}
			if err := tx.Unscoped().Delete(&model.MonitorHistory{}, "server_id = ?", id).Error; err != nil {
				return err
			}
			return nil
		})
		if err == nil {
			// 删除服务器
			onServerDeleteWithTaskClose(id)
			singleton.ReSortServer()
			audit.Record(c, audit.TypeConfig, "Server deleted", serverDetail)
		}
	case "notification":
		err = singleton.DB.Unscoped().Delete(&model.Notification{}, "id = ?", id).Error
		if err == nil {
			singleton.OnDeleteNotification(id)
		}
	case "ddns":
		err = singleton.DB.Unscoped().Delete(&model.DDNSProfile{}, "id = ?", id).Error
		if err == nil {
			singleton.OnDDNSUpdate()
		}
	case "nat":
		err = singleton.DB.Unscoped().Delete(&model.NAT{}, "id = ?", id).Error
		if err == nil {
			singleton.OnNATUpdate()
		}
	case "monitor":
		err = singleton.DB.Unscoped().Delete(&model.Monitor{}, "id = ?", id).Error
		if err == nil {
			singleton.ServiceSentinelShared.OnMonitorDelete(id)
			err = singleton.DB.Unscoped().Delete(&model.MonitorHistory{}, "monitor_id = ?", id).Error
		}
	case "cron":
		err = singleton.DB.Unscoped().Delete(&model.Cron{}, "id = ?", id).Error
		if err == nil {
			singleton.CronLock.Lock()
			defer singleton.CronLock.Unlock()
			cr := singleton.Crons[id]
			if cr != nil && cr.CronJobID != 0 {
				singleton.Cron.Remove(cr.CronJobID)
			}
			delete(singleton.Crons, id)
		}
	case "alert-rule":
		err = singleton.DB.Unscoped().Delete(&model.AlertRule{}, "id = ?", id).Error
		if err == nil {
			singleton.OnDeleteAlert(id)
		}
	case "subscription":
		if !singleton.Conf.EnableSubscription {
			writeAPIError(c, http.StatusNotFound, "Subscription management is not enabled")
			return
		}
		var subscription model.Subscription
		if err = singleton.DB.First(&subscription, id).Error; err == nil {
			err = singleton.DB.Transaction(func(tx *gorm.DB) error {
				if err := tx.Unscoped().Delete(&subscription).Error; err != nil {
					return err
				}
				var rules []model.AlertRule
				if err := tx.Find(&rules).Error; err != nil {
					return err
				}
				for i := range rules {
					if !rules[i].IsSubscriptionExpirationRule() || !rules[i].Rules[0].Ignore[id] {
						continue
					}
					delete(rules[i].Rules[0].Ignore, id)
					if err := tx.Save(&rules[i]).Error; err != nil {
						return err
					}
				}
				return nil
			})
			if err == nil {
				audit.Record(c, audit.TypeConfig, "Subscription deleted", fmt.Sprintf("subscription: %s (ID %d)", subscription.Name, subscription.ID))
			}
		}
	default:
		writeAPIError(c, http.StatusBadRequest, "Unsupported model")
		return
	}
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeAPIError(c, http.StatusNotFound, "Record not found")
			return
		}
		writeAPIError(c, http.StatusInternalServerError, fmt.Sprintf("Database error: %s", err))
		return
	}
	c.JSON(http.StatusOK, model.Response{
		Code: http.StatusOK,
	})
}

type searchResult struct {
	Name  string `json:"name,omitempty"`
	Value uint64 `json:"value,omitempty"`
	Text  string `json:"text,omitempty"`
}

// sortedSearchResult 在通用搜索结果上附带排序值（服务器、订阅）
type sortedSearchResult struct {
	searchResult
	DisplayIndex int `json:"display_index"`
}

func (ma *memberAPI) searchServer(c *gin.Context) {
	var servers []model.Server
	likeWord := "%" + c.Query("word") + "%"
	// 与服务器管理页一致：排序值降序，相同则 ID 升序
	singleton.DB.Select("id,name,display_index").Where("id = ? OR name LIKE ? OR tag LIKE ? OR note LIKE ?",
		c.Query("word"), likeWord, likeWord, likeWord).Order("display_index DESC, id ASC").Find(&servers)

	var resp []sortedSearchResult
	for i := 0; i < len(servers); i++ {
		resp = append(resp, sortedSearchResult{
			searchResult: searchResult{
				Value: servers[i].ID,
				Name:  servers[i].Name,
				Text:  servers[i].Name,
			},
			DisplayIndex: servers[i].DisplayIndex,
		})
	}

	c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"results": resp,
	})
}

func (ma *memberAPI) searchSubscription(c *gin.Context) {
	if !singleton.Conf.EnableSubscription {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "code": http.StatusNotFound, "message": "Subscription management is not enabled"})
		return
	}
	var subscriptions []model.Subscription
	likeWord := "%" + c.Query("word") + "%"
	// 与订阅管理页一致：排序值降序，相同则 ID 升序
	singleton.DB.Select("id,name,display_index").Where("id = ? OR name LIKE ? OR group_name LIKE ? OR note LIKE ?",
		c.Query("word"), likeWord, likeWord, likeWord).Order("display_index DESC, id ASC").Find(&subscriptions)
	resp := make([]sortedSearchResult, 0, len(subscriptions))
	for i := range subscriptions {
		resp = append(resp, sortedSearchResult{
			searchResult: searchResult{Value: subscriptions[i].ID, Name: subscriptions[i].Name, Text: subscriptions[i].Name},
			DisplayIndex: subscriptions[i].DisplayIndex,
		})
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "results": resp})
}

type subscriptionForm struct {
	ID           uint64
	Name         string
	StartDate    string
	EndDate      string
	Price        string
	PriceUnit    string
	Currency     string
	Link         string
	DisplayIndex int
	Note         string
	Group        string
	AutoRenewal  string
	Enable       string
	Server       bool
}

func parseOptionalSubscriptionDate(value string) (time.Time, error) {
	if strings.TrimSpace(value) == "" {
		return time.Time{}, nil
	}
	parsed, ok := model.ParseSubscriptionDate(value)
	if !ok {
		return time.Time{}, errors.New("invalid date format")
	}
	return parsed, nil
}

func normalizeSubscriptionLink(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	lower := strings.ToLower(value)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return value
	}
	return "https://" + value
}

func (ma *memberAPI) addOrEditSubscription(c *gin.Context) {
	if !singleton.Conf.EnableSubscription {
		writeAPIError(c, http.StatusNotFound, "Subscription management is not enabled")
		return
	}
	var form subscriptionForm
	if err := c.ShouldBindJSON(&form); err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	if form.Server {
		if !singleton.Conf.SyncServerSubscription {
			writeAPIError(c, http.StatusBadRequest, "Server subscription sync is not enabled")
			return
		}
		ma.saveServerBilling(c, serverBillingForm{
			ID:          form.ID,
			StartDate:   form.StartDate,
			EndDate:     form.EndDate,
			Price:       form.Price,
			PriceUnit:   form.PriceUnit,
			Currency:    form.Currency,
			AutoRenewal: form.AutoRenewal,
			Link:        form.Link,
		})
		return
	}
	form.Name = strings.TrimSpace(form.Name)
	form.Group = strings.TrimSpace(form.Group)
	form.Currency = strings.ToUpper(strings.TrimSpace(form.Currency))
	if form.Name == "" {
		writeAPIError(c, http.StatusBadRequest, "Subscription name cannot be empty")
		return
	}
	if form.Group == "" {
		form.Group = "Default"
	}
	if form.Currency == "" {
		form.Currency = singleton.Conf.BaseCurrency
		if form.Currency == "" {
			form.Currency = "USD"
		}
	}
	if !model.IsSupportedCurrency(form.Currency) {
		writeAPIError(c, http.StatusBadRequest, "Unsupported billing currency")
		return
	}
	startDate, err := parseOptionalSubscriptionDate(form.StartDate)
	if err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	endDate, err := parseOptionalSubscriptionDate(form.EndDate)
	if err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	if !startDate.IsZero() && !endDate.IsZero() && endDate.Before(startDate) {
		writeAPIError(c, http.StatusBadRequest, "End date cannot be earlier than start date")
		return
	}
	autoRenewal := form.AutoRenewal == "on"
	subscription := model.Subscription{
		Name:         form.Name,
		StartDate:    startDate,
		EndDate:      endDate,
		Price:        strings.TrimSpace(form.Price),
		PriceUnit:    strings.TrimSpace(form.PriceUnit),
		Currency:     form.Currency,
		Link:         normalizeSubscriptionLink(form.Link),
		Note:         strings.TrimSpace(form.Note),
		Group:        form.Group,
		AutoRenewal:  autoRenewal,
		Disabled:     form.Enable == "off",
		DisplayIndex: form.DisplayIndex,
	}
	if form.ID == 0 {
		err = singleton.DB.Create(&subscription).Error
	} else {
		var existing model.Subscription
		if err = singleton.DB.First(&existing, form.ID).Error; err == nil {
			subscription.ID = existing.ID
			err = singleton.DB.Model(&existing).Select("Name", "StartDate", "EndDate", "Price", "PriceUnit", "Currency", "Link", "Note", "Group", "AutoRenewal", "Disabled", "DisplayIndex").Updates(subscription).Error
		}
	}
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeAPIError(c, http.StatusNotFound, "Subscription not found")
			return
		}
		writeAPIError(c, http.StatusInternalServerError, fmt.Sprintf("Database error: %s", err))
		return
	}
	action := "Subscription created"
	if form.ID != 0 {
		action = "Subscription updated"
	}
	audit.Record(c, audit.TypeConfig, action, fmt.Sprintf("subscription: %s (ID %d)", subscription.Name, subscription.ID))
	c.JSON(http.StatusOK, model.Response{Code: http.StatusOK})
}

type serverBillingForm struct {
	ID          uint64
	StartDate   string
	EndDate     string
	Price       string
	PriceUnit   string
	Currency    string
	AutoRenewal string
	Link        string
}

func (ma *memberAPI) updateServerBilling(c *gin.Context) {
	var form serverBillingForm
	if err := c.ShouldBindJSON(&form); err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	ma.saveServerBilling(c, form)
}

func (ma *memberAPI) saveServerBilling(c *gin.Context, form serverBillingForm) {
	if form.ID == 0 {
		writeAPIError(c, http.StatusBadRequest, "Missing server ID")
		return
	}
	var server model.Server
	if err := singleton.DB.First(&server, form.ID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeAPIError(c, http.StatusNotFound, "Server not found")
			return
		}
		writeAPIError(c, http.StatusInternalServerError, fmt.Sprintf("Database error: %s", err))
		return
	}
	price := strings.TrimSpace(form.Price)
	priceUnit := model.CanonicalSubscriptionCycle(form.PriceUnit)
	currency := strings.ToUpper(strings.TrimSpace(form.Currency))
	if currency != "" && !model.IsSupportedCurrency(currency) {
		writeAPIError(c, http.StatusBadRequest, "Unsupported billing currency")
		return
	}
	if currency == "" && price != "" {
		currency = model.DetectCurrency(price)
		if currency == "" {
			currency = singleton.Conf.BaseCurrency
			if currency == "" {
				currency = "USD"
			}
		}
	}
	startDate, err := parseOptionalSubscriptionDate(form.StartDate)
	if err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	var endDate time.Time
	if !model.IsLifetimeSubscriptionCycle(priceUnit) {
		endDate, err = parseOptionalSubscriptionDate(form.EndDate)
		if err != nil {
			writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
			return
		}
		if !startDate.IsZero() && !endDate.IsZero() && endDate.Before(startDate) {
			writeAPIError(c, http.StatusBadRequest, "End date cannot be earlier than start date")
			return
		}
	}
	autoRenewal := form.AutoRenewal == "on"
	link := normalizeSubscriptionLink(form.Link)
	updates := map[string]any{
		"start_date":   startDate,
		"end_date":     endDate,
		"price":        price,
		"price_unit":   priceUnit,
		"currency":     currency,
		"auto_renewal": autoRenewal,
		"link":         link,
	}
	if err := singleton.DB.Model(&server).Updates(updates).Error; err != nil {
		writeAPIError(c, http.StatusInternalServerError, fmt.Sprintf("Database error: %s", err))
		return
	}
	// 锁顺序与 ReSortServer 保持一致（先 ServerLock 后 SortedServerLock），避免死锁
	singleton.ServerLock.Lock()
	singleton.SortedServerLock.Lock()
	if running := singleton.ServerList[server.ID]; running != nil {
		running.StartDate = startDate
		running.EndDate = endDate
		running.Price = price
		running.PriceUnit = priceUnit
		running.Currency = currency
		running.AutoRenewal = autoRenewal
		running.Link = link
	}
	singleton.SortedServerLock.Unlock()
	singleton.ServerLock.Unlock()
	audit.Record(c, audit.TypeConfig, "Server billing updated", fmt.Sprintf("server: %s (ID %d)", server.Name, server.ID))
	c.JSON(http.StatusOK, model.Response{Code: http.StatusOK})
}

func (ma *memberAPI) refreshCurrencyRates(c *gin.Context) {
	if err := singleton.RefreshCurrencyRates(); err != nil {
		writeAPIError(c, http.StatusBadGateway, "Failed to refresh currency rates")
		return
	}
	audit.Record(c, audit.TypeConfig, "Currency rates refreshed", fmt.Sprintf("provider: %s", singleton.Conf.CurrencyProvider))
	c.JSON(http.StatusOK, model.Response{Code: http.StatusOK})
}

type batchUpdateSubscriptionGroupRequest struct {
	Subscriptions []uint64
	Group         string
}

func (ma *memberAPI) batchUpdateSubscriptionGroup(c *gin.Context) {
	if !singleton.Conf.EnableSubscription {
		writeAPIError(c, http.StatusNotFound, "Subscription management is not enabled")
		return
	}
	var req batchUpdateSubscriptionGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	if len(req.Subscriptions) == 0 {
		writeAPIError(c, http.StatusBadRequest, "No subscriptions selected")
		return
	}
	req.Group = strings.TrimSpace(req.Group)
	if req.Group == "" {
		req.Group = "Default"
	}
	result := singleton.DB.Model(&model.Subscription{}).Where("id IN ?", req.Subscriptions).Update("group_name", req.Group)
	if result.Error != nil {
		writeAPIError(c, http.StatusInternalServerError, fmt.Sprintf("Database error: %s", result.Error))
		return
	}
	audit.Record(c, audit.TypeConfig, "Subscription groups updated",
		fmt.Sprintf("subscriptions: %v, group: %q", req.Subscriptions, req.Group))
	c.JSON(http.StatusOK, model.Response{Code: http.StatusOK})
}

func (ma *memberAPI) searchTask(c *gin.Context) {
	var tasks []model.Cron
	likeWord := "%" + c.Query("word") + "%"
	singleton.DB.Select("id,name").Where("id = ? OR name LIKE ?",
		c.Query("word"), likeWord).Order("id ASC").Find(&tasks)

	var resp []searchResult
	for i := 0; i < len(tasks); i++ {
		resp = append(resp, searchResult{
			Value: tasks[i].ID,
			Name:  tasks[i].Name,
			Text:  tasks[i].Name,
		})
	}

	c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"results": resp,
	})
}

func (ma *memberAPI) searchDDNS(c *gin.Context) {
	var ddns []model.DDNSProfile
	likeWord := "%" + c.Query("word") + "%"
	singleton.DB.Select("id,name").Where("id = ? OR name LIKE ?",
		c.Query("word"), likeWord).Order("id ASC").Find(&ddns)

	var resp []searchResult
	for i := 0; i < len(ddns); i++ {
		resp = append(resp, searchResult{
			Value: ddns[i].ID,
			Name:  ddns[i].Name,
			Text:  ddns[i].Name,
		})
	}

	c.JSON(http.StatusOK, map[string]interface{}{
		"success": true,
		"results": resp,
	})
}

type serverForm struct {
	ID              uint64
	Name            string `binding:"required"`
	DisplayIndex    int
	Secret          string
	Tag             string
	Note            string
	PublicNote      string
	Link            string
	HideForGuest    string
	EnableDDNS      string
	DDNSProfilesRaw string
}

func (ma *memberAPI) addOrEditServer(c *gin.Context) {
	var sf serverForm
	var s model.Server
	var isEdit bool
	if err := c.ShouldBindJSON(&sf); err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	if len([]rune(sf.Name)) > 256 {
		writeAPIError(c, http.StatusBadRequest, "Server name must not exceed 256 characters")
		return
	}
	s.Name = sf.Name
	s.Secret = strings.TrimSpace(sf.Secret)
	s.DisplayIndex = sf.DisplayIndex
	s.ID = sf.ID
	s.Tag = sf.Tag
	s.Note = sf.Note
	s.PublicNote = sf.PublicNote
	s.Link = normalizeSubscriptionLink(sf.Link)
	s.HideForGuest = sf.HideForGuest == "on"
	s.EnableDDNS = sf.EnableDDNS == "on"
	s.DDNSProfilesRaw = sf.DDNSProfilesRaw
	if err := utils.Json.Unmarshal([]byte(sf.DDNSProfilesRaw), &s.DDNSProfiles); err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	if s.ID == 0 {
		secret, err := utils.GenerateRandomString(18)
		if err != nil {
			writeAPIError(c, http.StatusInternalServerError, fmt.Sprintf("Failed to generate server secret: %s", err))
			return
		}
		s.Secret = secret
		if err := singleton.DB.Create(&s).Error; err != nil {
			writeAPIError(c, http.StatusInternalServerError, fmt.Sprintf("Database error: %s", err))
			return
		}
	} else {
		if s.Secret == "" {
			writeAPIError(c, http.StatusBadRequest, "Server secret cannot be empty")
			return
		}
		var existing model.Server
		if err := singleton.DB.First(&existing, s.ID).Error; err == nil {
			s.CopyBillingFrom(&existing)
			if strings.TrimSpace(sf.Link) != "" {
				s.Link = normalizeSubscriptionLink(sf.Link)
			}
		}
		isEdit = true
		if err := singleton.DB.Save(&s).Error; err != nil {
			writeAPIError(c, http.StatusInternalServerError, fmt.Sprintf("Database error: %s", err))
			return
		}
	}
	if isEdit {
		singleton.ServerLock.Lock()
		running := singleton.ServerList[s.ID]
		if running == nil {
			// DB 已 Save 成功，但内存中无此 server（启动后外部写入等罕见场景）；
			// 不做运行时状态拷贝与内存索引更新，避免 nil 解引用。下次重启会从 DB 重新加载。
			singleton.ServerLock.Unlock()
			audit.Record(c, audit.TypeConfig, "Server updated",
				fmt.Sprintf("server: %s (ID %d)", s.Name, s.ID))
			c.JSON(http.StatusOK, model.Response{
				Code: http.StatusOK,
			})
			return
		}
		s.CopyFromRunningServer(running)
		// 如果修改了 Secret
		if s.Secret != running.Secret {
			// 删除旧 Secret-ID 绑定关系
			singleton.SecretToID[s.Secret] = s.ID
			// 设置新的 Secret-ID 绑定关系
			delete(singleton.SecretToID, running.Secret)
		}
		// 如果修改了Tag
		oldTag := running.Tag
		newTag := s.Tag
		if newTag != oldTag {
			index := -1
			for i := 0; i < len(singleton.ServerTagToIDList[oldTag]); i++ {
				if singleton.ServerTagToIDList[oldTag][i] == s.ID {
					index = i
					break
				}
			}
			if index > -1 {
				// 删除旧 Tag-ID 绑定关系
				singleton.ServerTagToIDList[oldTag] = append(singleton.ServerTagToIDList[oldTag][:index], singleton.ServerTagToIDList[oldTag][index+1:]...)
				if len(singleton.ServerTagToIDList[oldTag]) == 0 {
					delete(singleton.ServerTagToIDList, oldTag)
				}
			}
			// 设置新的 Tag-ID 绑定关系
			singleton.ServerTagToIDList[newTag] = append(singleton.ServerTagToIDList[newTag], s.ID)
		}

		//只有修改了 PublicNote 才重新解析国家码
		if s.PublicNote != running.PublicNote {
			// 生效自定义国家码
			publicCountryCode := singleton.ParseCountryCodeFromJson([]byte(s.PublicNote))
			if publicCountryCode != nil {
				s.Host.CountryCode = *publicCountryCode
			}
		}

		singleton.ServerList[s.ID] = &s
		singleton.ServerLock.Unlock()
	} else {
		s.Host = &model.Host{}
		s.State = &model.HostState{}
		s.TaskCloseLock = new(sync.Mutex)
		s.TaskSendLock = new(sync.Mutex)
		s.TaskDispatchLock = new(sync.Mutex)
		s.TaskDispatchSem = make(chan struct{}, model.TaskDispatchSlotLimit)
		s.RuntimeLock = new(sync.RWMutex)
		singleton.ServerLock.Lock()
		singleton.SecretToID[s.Secret] = s.ID
		singleton.ServerList[s.ID] = &s
		singleton.ServerTagToIDList[s.Tag] = append(singleton.ServerTagToIDList[s.Tag], s.ID)
		singleton.ServerLock.Unlock()
	}
	singleton.ReSortServer()
	if isEdit {
		audit.Record(c, audit.TypeConfig, "Server updated",
			fmt.Sprintf("server: %s (ID %d)", s.Name, s.ID))
	} else {
		audit.Record(c, audit.TypeConfig, "Server created",
			fmt.Sprintf("server: %s (ID %d)", s.Name, s.ID))
	}
	c.JSON(http.StatusOK, model.Response{
		Code: http.StatusOK,
	})
}

type monitorForm struct {
	ID                     uint64
	Name                   string
	Target                 string
	Type                   uint8
	Cover                  uint8
	Notify                 string
	NotificationTag        string
	SkipServersRaw         string
	Duration               uint64
	MinLatency             float32
	MaxLatency             float32
	LatencyNotify          string
	EnableTriggerTask      string
	EnableShowInService    string
	Enabled                *string
	FailTriggerTasksRaw    string
	RecoverTriggerTasksRaw string
}

func (ma *memberAPI) addOrEditMonitor(c *gin.Context) {
	var mf monitorForm
	var m model.Monitor
	if err := c.ShouldBindJSON(&mf); err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	// 监控任务会按原类型下发给 Agent，只允许监控类型，防止借此下发命令等任务绕过敏感操作授权
	if mf.Type != model.TaskTypeHTTPGet && mf.Type != model.TaskTypeICMPPing && mf.Type != model.TaskTypeTCPPing {
		writeAPIError(c, http.StatusBadRequest, "Unsupported monitor type")
		return
	}
	if mf.Cover > model.MonitorCoverIgnoreAll {
		writeAPIError(c, http.StatusBadRequest, "Unsupported monitor coverage")
		return
	}
	m.Name = mf.Name
	m.Target = strings.TrimSpace(mf.Target)
	m.Type = mf.Type
	m.ID = mf.ID
	m.SkipServersRaw = mf.SkipServersRaw
	m.Cover = mf.Cover
	m.Notify = mf.Notify == "on"
	m.NotificationTag = mf.NotificationTag
	m.Duration = mf.Duration
	m.LatencyNotify = mf.LatencyNotify == "on"
	m.MinLatency = mf.MinLatency
	m.MaxLatency = mf.MaxLatency
	m.EnableShowInService = mf.EnableShowInService == "on"
	if mf.Enabled != nil {
		m.Disabled = *mf.Enabled != "on"
	}
	m.EnableTriggerTask = mf.EnableTriggerTask == "on"
	m.RecoverTriggerTasksRaw = mf.RecoverTriggerTasksRaw
	m.FailTriggerTasksRaw = mf.FailTriggerTasksRaw
	if err := m.InitSkipServers(); err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	// 保证NotificationTag不为空
	if m.NotificationTag == "" {
		m.NotificationTag = "default"
	}
	if err := utils.Json.Unmarshal([]byte(mf.FailTriggerTasksRaw), &m.FailTriggerTasks); err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	if err := utils.Json.Unmarshal([]byte(mf.RecoverTriggerTasksRaw), &m.RecoverTriggerTasks); err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	var err error
	if m.ID == 0 {
		err = singleton.DB.Create(&m).Error
	} else if mf.Enabled == nil {
		// 旧客户端省略开关时，保留数据库中的值，并将其同步给调度器。
		err = singleton.DB.Transaction(func(tx *gorm.DB) error {
			if err := tx.Omit("Disabled").Save(&m).Error; err != nil {
				return err
			}
			return tx.Model(&model.Monitor{}).Select("disabled").Where("id = ?", m.ID).Row().Scan(&m.Disabled)
		})
	} else {
		err = singleton.DB.Save(&m).Error
	}
	if err == nil {
		if m.Cover == 0 {
			err = singleton.DB.Unscoped().Delete(&model.MonitorHistory{}, "monitor_id = ? and server_id in (?)", m.ID, strings.Split(m.SkipServersRaw[1:len(m.SkipServersRaw)-1], ",")).Error
		} else {
			err = singleton.DB.Unscoped().Delete(&model.MonitorHistory{}, "monitor_id = ? and server_id not in (?)", m.ID, strings.Split(m.SkipServersRaw[1:len(m.SkipServersRaw)-1], ",")).Error
		}
	}
	if err == nil {
		err = singleton.ServiceSentinelShared.OnMonitorUpdate(m)
	}
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, fmt.Sprintf("Failed to save monitor: %s", err))
		return
	}
	c.JSON(http.StatusOK, model.Response{
		Code: http.StatusOK,
	})
}

type cronForm struct {
	ID              uint64
	TaskType        uint8 // 0:计划任务 1:触发任务
	Name            string
	Scheduler       string
	Command         string
	ServersRaw      string
	Cover           uint8
	PushSuccessful  string
	NotificationTag string
}

func (ma *memberAPI) addOrEditCron(c *gin.Context) {
	var cf cronForm
	var cr model.Cron
	if err := c.ShouldBindJSON(&cf); err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	cr.TaskType = cf.TaskType
	cr.Name = cf.Name
	cr.Scheduler = cf.Scheduler
	cr.Command = cf.Command
	cr.ServersRaw = cf.ServersRaw
	cr.PushSuccessful = cf.PushSuccessful == "on"
	cr.NotificationTag = cf.NotificationTag
	cr.ID = cf.ID
	cr.Cover = cf.Cover
	if err := utils.Json.Unmarshal([]byte(cf.ServersRaw), &cr.Servers); err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}

	// 计划任务类型不得使用触发服务器执行方式
	if cr.TaskType == model.CronTypeCronTask && cr.Cover == model.CronCoverAlertTrigger {
		writeAPIError(c, http.StatusBadRequest, "Scheduled task cannot use alert-triggered server execution mode")
		return
	}

	tx := singleton.DB.Begin()
	// 保证NotificationTag不为空
	if cr.NotificationTag == "" {
		cr.NotificationTag = "default"
	}
	var err error
	if cf.ID == 0 {
		err = tx.Create(&cr).Error
	} else {
		err = tx.Save(&cr).Error
	}
	statusCode := http.StatusInternalServerError
	if err == nil {
		// 对于计划任务类型，需要更新CronJob
		if cf.TaskType == model.CronTypeCronTask {
			cr.CronJobID, err = singleton.Cron.AddFunc(cr.Scheduler, singleton.CronTrigger(cr))
			if err != nil {
				statusCode = http.StatusBadRequest
			}
		}
	}
	if err == nil {
		err = tx.Commit().Error
	} else {
		tx.Rollback()
	}
	if err != nil {
		writeAPIError(c, statusCode, fmt.Sprintf("Failed to save scheduled task: %s", err))
		return
	}

	singleton.CronLock.Lock()
	defer singleton.CronLock.Unlock()
	crOld := singleton.Crons[cr.ID]
	if crOld != nil && crOld.CronJobID != 0 {
		singleton.Cron.Remove(crOld.CronJobID)
	}

	delete(singleton.Crons, cr.ID)
	singleton.Crons[cr.ID] = &cr

	c.JSON(http.StatusOK, model.Response{
		Code: http.StatusOK,
	})
}

func (ma *memberAPI) manualTrigger(c *gin.Context) {
	var cr model.Cron
	if err := singleton.DB.First(&cr, "id = ?", c.Param("id")).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeAPIError(c, http.StatusNotFound, "Scheduled task not found")
			return
		}
		writeAPIError(c, http.StatusInternalServerError, fmt.Sprintf("Database error: %s", err))
		return
	}

	singleton.ManualTrigger(cr)

	c.JSON(http.StatusOK, model.Response{
		Code: http.StatusOK,
	})
}

type BatchUpdateServerGroupRequest struct {
	Servers []uint64
	Group   string
}

func (ma *memberAPI) batchUpdateServerGroup(c *gin.Context) {
	var req BatchUpdateServerGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeAPIError(c, http.StatusBadRequest, err.Error())
		return
	}

	if err := singleton.DB.Model(&model.Server{}).Where("id in (?)", req.Servers).Update("tag", req.Group).Error; err != nil {
		writeAPIError(c, http.StatusInternalServerError, fmt.Sprintf("Database error: %s", err))
		return
	}

	singleton.ServerLock.Lock()

	for i := 0; i < len(req.Servers); i++ {
		serverId := req.Servers[i]
		// 跳过不存在的 serverId，避免 nil 解引用（客户端可能传入已删除的 ID）
		running := singleton.ServerList[serverId]
		if running == nil {
			continue
		}
		var s model.Server
		copier.Copy(&s, running)
		s.CopyFromRunningServer(running)
		s.Tag = req.Group
		// 如果修改了Ta
		oldTag := running.Tag
		newTag := s.Tag
		if newTag != oldTag {
			index := -1
			for i := 0; i < len(singleton.ServerTagToIDList[oldTag]); i++ {
				if singleton.ServerTagToIDList[oldTag][i] == s.ID {
					index = i
					break
				}
			}
			if index > -1 {
				// 删除旧 Tag-ID 绑定关系
				singleton.ServerTagToIDList[oldTag] = append(singleton.ServerTagToIDList[oldTag][:index], singleton.ServerTagToIDList[oldTag][index+1:]...)
				if len(singleton.ServerTagToIDList[oldTag]) == 0 {
					delete(singleton.ServerTagToIDList, oldTag)
				}
			}
			// 设置新的 Tag-ID 绑定关系
			singleton.ServerTagToIDList[newTag] = append(singleton.ServerTagToIDList[newTag], s.ID)
		}
		singleton.ServerList[s.ID] = &s
	}

	singleton.ServerLock.Unlock()

	singleton.ReSortServer()

	c.JSON(http.StatusOK, model.Response{
		Code: http.StatusOK,
	})
}

func (ma *memberAPI) forceUpdate(c *gin.Context) {
	var forceUpdateServers []uint64
	if err := c.ShouldBindJSON(&forceUpdateServers); err != nil {
		writeAPIError(c, http.StatusBadRequest, err.Error())
		return
	}

	var executeResult bytes.Buffer

	for i := 0; i < len(forceUpdateServers); i++ {
		singleton.ServerLock.RLock()
		server := singleton.ServerList[forceUpdateServers[i]]
		singleton.ServerLock.RUnlock()
		if server != nil && server.TaskStream != nil {
			if err := server.SendTask(&proto.Task{
				Type: model.TaskTypeUpgrade,
			}); err != nil {
				executeResult.WriteString(fmt.Sprintf("%d failed to send command: %+v<br/>", forceUpdateServers[i], err))
			} else {
				executeResult.WriteString(fmt.Sprintf("%d command sent<br/>", forceUpdateServers[i]))
			}
		} else {
			executeResult.WriteString(fmt.Sprintf("%d offline<br/>", forceUpdateServers[i]))
		}
	}

	c.JSON(http.StatusOK, model.Response{
		Code:    http.StatusOK,
		Message: executeResult.String(),
	})
}

type notificationForm struct {
	ID             uint64
	Name           string
	Tag            string // 分组名
	Type           uint8
	URL            string
	RequestMethod  int
	RequestType    int
	RequestHeader  string
	RequestBody    string
	VerifySSL      string
	SkipCheck      string
	TelegramToken  string
	TelegramChatID string
	SMTPHost       string
	SMTPPort       int
	SMTPTLS        string
	SMTPUsername   string
	SMTPPassword   string
	EmailTo        string
}

func (ma *memberAPI) addOrEditNotification(c *gin.Context) {
	var nf notificationForm
	if err := c.ShouldBindJSON(&nf); err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	n, err := notificationFromForm(nf)
	if err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	ns := model.NotificationServerBundle{
		Notification: &n,
		Server:       nil,
		Loc:          singleton.Loc,
	}
	if n.Type == model.NotificationTypeWebhook && nf.SkipCheck != "on" {
		if err := ns.Send("This is a test message"); err != nil {
			writeAPIError(c, http.StatusBadGateway, fmt.Sprintf("Notification test failed: %s", err))
			return
		}
	}
	// 保证Tag不为空
	if n.Tag == "" {
		n.Tag = "default"
	}
	if n.ID == 0 {
		err = singleton.DB.Create(&n).Error
	} else {
		err = singleton.DB.Save(&n).Error
	}
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, fmt.Sprintf("Database error: %s", err))
		return
	}
	singleton.OnRefreshOrAddNotification(&n)
	c.JSON(http.StatusOK, model.Response{
		Code: http.StatusOK,
	})
}

func (ma *memberAPI) testNotification(c *gin.Context) {
	var nf notificationForm
	if err := c.ShouldBindJSON(&nf); err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	n, err := notificationFromForm(nf)
	if err != nil {
		writeAPIError(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := (&model.NotificationServerBundle{Notification: &n, Loc: singleton.Loc}).Send("This is a test message"); err != nil {
		writeAPIError(c, http.StatusBadGateway, err.Error())
		return
	}
	c.JSON(http.StatusOK, model.Response{Code: http.StatusOK})
}

func notificationFromForm(nf notificationForm) (model.Notification, error) {
	n := model.Notification{
		Name:           strings.TrimSpace(nf.Name),
		Tag:            strings.TrimSpace(nf.Tag),
		Type:           nf.Type,
		URL:            strings.TrimSpace(nf.URL),
		RequestMethod:  nf.RequestMethod,
		RequestType:    nf.RequestType,
		RequestHeader:  nf.RequestHeader,
		RequestBody:    nf.RequestBody,
		TelegramToken:  strings.TrimSpace(nf.TelegramToken),
		TelegramChatID: strings.TrimSpace(nf.TelegramChatID),
		SMTPHost:       strings.TrimSpace(nf.SMTPHost),
		SMTPPort:       nf.SMTPPort,
		SMTPTLS:        nf.SMTPTLS == "on",
		SMTPUsername:   strings.TrimSpace(nf.SMTPUsername),
		SMTPPassword:   nf.SMTPPassword,
		EmailTo:        strings.TrimSpace(nf.EmailTo),
	}
	n.ID = nf.ID
	verifySSL := nf.VerifySSL == "on"
	n.VerifySSL = &verifySSL
	if n.Tag == "" {
		n.Tag = "default"
	}
	if n.Type > model.NotificationTypeEmail {
		return n, errors.New("invalid notification type")
	}
	if n.ID != 0 && (n.TelegramToken == "********" || n.SMTPPassword == "********") {
		var old model.Notification
		if err := singleton.DB.First(&old, n.ID).Error; err != nil {
			return n, err
		}
		if n.TelegramToken == "********" {
			n.TelegramToken = old.TelegramToken
		}
		if n.SMTPPassword == "********" {
			n.SMTPPassword = old.SMTPPassword
		}
	}
	if n.SMTPPort == 0 {
		if n.SMTPTLS {
			n.SMTPPort = 465
		} else {
			n.SMTPPort = 25
		}
	}
	switch n.Type {
	case model.NotificationTypeWebhook:
		n.TelegramToken, n.TelegramChatID = "", ""
		n.SMTPHost, n.SMTPUsername, n.SMTPPassword, n.EmailTo = "", "", "", ""
		n.SMTPPort = 0
		n.SMTPTLS = false
	case model.NotificationTypeTelegram:
		if n.TelegramToken == "" || n.TelegramChatID == "" {
			return n, errors.New("Telegram token and chat ID are required")
		}
		n.SMTPHost, n.SMTPUsername, n.SMTPPassword, n.EmailTo = "", "", "", ""
		n.SMTPPort = 0
		n.SMTPTLS = false
	case model.NotificationTypeEmail:
		if n.SMTPHost == "" || n.SMTPUsername == "" || n.SMTPPassword == "" || n.EmailTo == "" {
			return n, errors.New("incomplete email notification configuration")
		}
		n.TelegramToken, n.TelegramChatID = "", ""
	}
	return n, nil
}

type ddnsForm struct {
	ID                 uint64
	MaxRetries         uint64
	EnableIPv4         string
	EnableIPv6         string
	Name               string
	Provider           uint8
	DomainsRaw         string
	AccessID           string
	AccessSecret       string
	WebhookURL         string
	WebhookMethod      uint8
	WebhookRequestType uint8
	WebhookRequestBody string
	WebhookHeaders     string
}

func (ma *memberAPI) addOrEditDDNS(c *gin.Context) {
	var df ddnsForm
	var p model.DDNSProfile
	if err := c.ShouldBindJSON(&df); err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	if df.MaxRetries < 1 || df.MaxRetries > 10 {
		writeAPIError(c, http.StatusBadRequest, "Max retries must be an integer between 1 and 10")
		return
	}
	p.Name = df.Name
	p.ID = df.ID
	enableIPv4 := df.EnableIPv4 == "on"
	enableIPv6 := df.EnableIPv6 == "on"
	p.EnableIPv4 = &enableIPv4
	p.EnableIPv6 = &enableIPv6
	p.MaxRetries = df.MaxRetries
	p.Provider = df.Provider
	p.DomainsRaw = df.DomainsRaw
	p.Domains = strings.Split(p.DomainsRaw, ",")
	p.AccessID = df.AccessID
	p.AccessSecret = df.AccessSecret
	p.WebhookURL = df.WebhookURL
	p.WebhookMethod = df.WebhookMethod
	p.WebhookRequestType = df.WebhookRequestType
	p.WebhookRequestBody = df.WebhookRequestBody
	p.WebhookHeaders = df.WebhookHeaders

	for n, domain := range p.Domains {
		// IDN to ASCII
		domainValid, domainErr := idna.Lookup.ToASCII(domain)
		if domainErr != nil {
			writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid domain %s: %v", domain, domainErr))
			return
		}
		p.Domains[n] = domainValid
	}
	var err error
	if p.ID == 0 {
		err = singleton.DB.Create(&p).Error
	} else {
		err = singleton.DB.Save(&p).Error
	}
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, fmt.Sprintf("Database error: %s", err))
		return
	}
	singleton.OnDDNSUpdate()
	c.JSON(http.StatusOK, model.Response{
		Code: http.StatusOK,
	})
}

type natForm struct {
	ID       uint64
	Name     string
	ServerID uint64
	Host     string
	Domain   string
}

func (ma *memberAPI) addOrEditNAT(c *gin.Context) {
	var nf natForm
	var n model.NAT
	if err := c.ShouldBindJSON(&nf); err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	n.Name = nf.Name
	n.ID = nf.ID
	n.Domain = nf.Domain
	n.Host = nf.Host
	n.ServerID = nf.ServerID
	var err error
	if n.ID == 0 {
		err = singleton.DB.Create(&n).Error
	} else {
		err = singleton.DB.Save(&n).Error
	}
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, fmt.Sprintf("Database error: %s", err))
		return
	}
	singleton.OnNATUpdate()
	c.JSON(http.StatusOK, model.Response{
		Code: http.StatusOK,
	})
}

type alertRuleForm struct {
	ID                     uint64
	AlertType              uint8
	Name                   string
	RulesRaw               string
	FailTriggerTasksRaw    string // 失败时触发的任务id
	RecoverTriggerTasksRaw string // 恢复时触发的任务id
	NotificationTag        string
	TriggerMode            int
	Enable                 string
	AdvanceDays            int
	DailyReminder          string
	Cover                  uint8
	SkipServersRaw         string
	SkipSubscriptionsRaw   string
}

func (ma *memberAPI) addOrEditAlertRule(c *gin.Context) {
	var arf alertRuleForm
	var r model.AlertRule
	if err := c.ShouldBindJSON(&arf); err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	if arf.AlertType == 1 || arf.AlertType == 2 {
		var selectedIDs []uint64
		selectedRaw := arf.SkipServersRaw
		ruleType := model.RuleTypeExpiration
		if arf.AlertType == 2 {
			if !singleton.Conf.EnableSubscription {
				writeAPIError(c, http.StatusNotFound, "Subscription management is not enabled")
				return
			}
			selectedRaw = arf.SkipSubscriptionsRaw
			ruleType = model.RuleTypeSubscriptionExpiration
		}
		if arf.AdvanceDays < 0 || arf.AdvanceDays > 365 {
			writeAPIError(c, http.StatusBadRequest, "Advance days must be between 0 and 365")
			return
		}
		if arf.Cover > model.RuleCoverIgnoreAll {
			writeAPIError(c, http.StatusBadRequest, "Invalid coverage")
			return
		}
		if err := utils.Json.Unmarshal([]byte(selectedRaw), &selectedIDs); err != nil {
			writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
			return
		}
		selected := make(map[uint64]bool, len(selectedIDs))
		for _, id := range selectedIDs {
			selected[id] = true
		}
		if arf.AlertType == 2 && len(selectedIDs) > 0 {
			var count int64
			if err := singleton.DB.Model(&model.Subscription{}).Where("id IN ?", selectedIDs).Count(&count).Error; err != nil {
				writeAPIError(c, http.StatusInternalServerError, fmt.Sprintf("Database error: %s", err))
				return
			}
			if count != int64(len(selected)) {
				writeAPIError(c, http.StatusBadRequest, "Contains non-existent subscription ID")
				return
			}
		}
		enable := arf.Enable == "on"
		r.ID = arf.ID
		r.Name = strings.TrimSpace(arf.Name)
		r.NotificationTag = strings.TrimSpace(arf.NotificationTag)
		if r.NotificationTag == "" {
			r.NotificationTag = "default"
		}
		r.Enable = &enable
		r.FailTriggerTasks = []uint64{}
		r.RecoverTriggerTasks = []uint64{}
		r.Rules = []model.Rule{{
			Type:          ruleType,
			AdvanceDays:   arf.AdvanceDays,
			DailyReminder: arf.DailyReminder == "on",
			Cover:         uint64(arf.Cover),
			Ignore:        selected,
		}}
		var err error
		if r.ID == 0 {
			err = singleton.DB.Create(&r).Error
		} else {
			err = singleton.DB.Save(&r).Error
		}
		if err != nil {
			writeAPIError(c, http.StatusInternalServerError, fmt.Sprintf("Database error: %s", err))
			return
		}
		c.JSON(http.StatusOK, model.Response{Code: http.StatusOK})
		singleton.OnRefreshOrAddAlert(r)
		go singleton.CheckExpirationReminders()
		return
	}
	if arf.AlertType > 2 {
		writeAPIError(c, http.StatusBadRequest, "Invalid alert type")
		return
	}
	if err := utils.Json.Unmarshal([]byte(arf.RulesRaw), &r.Rules); err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	if len(r.Rules) == 0 {
		writeAPIError(c, http.StatusBadRequest, "At least one rule must be defined")
		return
	}
	for i := 0; i < len(r.Rules); i++ {
		if !r.Rules[i].IsTransferDurationRule() {
			if r.Rules[i].Duration < 3 {
				writeAPIError(c, http.StatusBadRequest, "Duration must be at least 3")
				return
			}
		} else {
			if r.Rules[i].CycleInterval < 1 {
				writeAPIError(c, http.StatusBadRequest, "cycle_interval must be at least 1")
				return
			}
			if r.Rules[i].CycleStart == nil {
				writeAPIError(c, http.StatusBadRequest, "cycle_start is required")
				return
			}
			if r.Rules[i].CycleStart.After(time.Now()) {
				writeAPIError(c, http.StatusBadRequest, "cycle_start cannot be in the future")
				return
			}
		}
	}
	r.Name = arf.Name
	r.RulesRaw = arf.RulesRaw
	r.FailTriggerTasksRaw = arf.FailTriggerTasksRaw
	r.RecoverTriggerTasksRaw = arf.RecoverTriggerTasksRaw
	r.NotificationTag = arf.NotificationTag
	enable := arf.Enable == "on"
	r.TriggerMode = arf.TriggerMode
	r.Enable = &enable
	r.ID = arf.ID
	if err := utils.Json.Unmarshal([]byte(arf.FailTriggerTasksRaw), &r.FailTriggerTasks); err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	if err := utils.Json.Unmarshal([]byte(arf.RecoverTriggerTasksRaw), &r.RecoverTriggerTasks); err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	//保证NotificationTag不为空
	if r.NotificationTag == "" {
		r.NotificationTag = "default"
	}
	var err error
	if r.ID == 0 {
		err = singleton.DB.Create(&r).Error
	} else {
		err = singleton.DB.Save(&r).Error
	}
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, fmt.Sprintf("Database error: %s", err))
		return
	}
	singleton.OnRefreshOrAddAlert(r)
	c.JSON(http.StatusOK, model.Response{
		Code: http.StatusOK,
	})
}

type logoutForm struct {
	ID uint64
}

func (ma *memberAPI) logout(c *gin.Context) {
	admin := c.MustGet(model.CtxKeyAuthorizedUser).(*model.User)
	var lf logoutForm
	if err := c.ShouldBindJSON(&lf); err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}
	if lf.ID != admin.ID {
		writeAPIError(c, http.StatusForbidden, "User ID mismatch")
		return
	}
	/*
		singleton.DB.Model(admin).UpdateColumns(model.User{
			Token:        "",
			TokenExpired: time.Now().UTC(),
		})
	*/
	singleton.DB.Unscoped().Where("id = ? AND token = ?", admin.ID, admin.Token).Delete(&model.User{})
	mygin.RevokeTwoFactorGrant(admin.Token)
	mygin.ClearSessionCookies(c)
	c.JSON(http.StatusOK, model.Response{
		Code: http.StatusOK,
	})
	audit.Record(c, audit.TypeAuth, "Logout", fmt.Sprintf("session terminated, user: %s", admin.Login))

	if oidcLogoutUrl := singleton.Conf.Oauth2.OidcLogoutURL; oidcLogoutUrl != "" {
		// 重定向到 OIDC 退出登录地址。不知道为什么，这里的重定向不生效
		c.Redirect(http.StatusOK, oidcLogoutUrl)
	}
}

// totpStatus 返回双重验证是否启用及当前会话的敏感操作授权剩余秒数。
func (ma *memberAPI) totpStatus(c *gin.Context) {
	c.JSON(http.StatusOK, model.Response{
		Code: http.StatusOK,
		Result: gin.H{
			"enabled":        mygin.TwoFactorGrantRequired(),
			"grantRemaining": int(mygin.TwoFactorGrantRemaining(c).Seconds()),
		},
	})
}

// totpGrant 校验动态验证码，为当前会话授予 mygin.TwoFactorGrantTTL 的敏感操作授权。
func (ma *memberAPI) totpGrant(c *gin.Context, code string) {
	if !mygin.TwoFactorGrantRequired() {
		c.JSON(http.StatusOK, model.Response{Code: http.StatusOK})
		return
	}
	if !allowAuthRateLimitedCheck(c) {
		writeAPIError(c, http.StatusTooManyRequests, "Too many requests, please try again later")
		return
	}
	if mygin.TwoFactorGrantLocked(c) {
		writeAPIError(c, http.StatusForbidden, "Too many failed verification attempts, please log in again")
		return
	}
	if code == "" {
		writeAPIError(c, http.StatusBadRequest, "Please enter your two-factor verification code")
		return
	}
	if message := validateSettingChangeTwoFactor(true, singleton.Conf.Site.TwoFactorSecret, code); message != "" {
		left := mygin.RecordTwoFactorGrantFailure(c)
		audit.Record(c, audit.TypeSecurity, "Two-factor grant verification failed", "invalid two-factor code")
		statusCode := http.StatusUnauthorized
		if left <= 0 {
			message = "Too many failed verification attempts, please log in again"
			statusCode = http.StatusForbidden
		}
		writeAPIError(c, statusCode, message)
		return
	}
	if !mygin.GrantTwoFactor(c) {
		writeAPIError(c, http.StatusForbidden, "Current login session does not support sensitive operation authorization")
		return
	}
	audit.Record(c, audit.TypeSecurity, "Two-factor grant issued",
		fmt.Sprintf("sensitive operations unlocked for %d minutes", int(mygin.TwoFactorGrantTTL.Minutes())))
	c.JSON(http.StatusOK, model.Response{
		Code: http.StatusOK,
		Result: gin.H{
			"enabled":        true,
			"grantRemaining": int(mygin.TwoFactorGrantTTL.Seconds()),
		},
	})
}

type settingForm struct {
	Title                           string
	Admin                           string
	Language                        string
	Theme                           string
	DashboardTheme                  string
	CustomCode                      string
	CustomCodeDashboard             string
	CustomNameservers               string
	ViewPassword                    string
	IgnoredIPNotification           string
	IPChangeNotificationTag         string // IP变更提醒的通知组
	GRPCHost                        string
	GRPCDiscoverKey                 string
	Cover                           uint8
	Password                        string
	TwoFactorCode                   string
	PasskeyAssertion                string
	UseExternalGeoIP                string
	EnableIPChangeNotification      string
	EnablePlainIPInNotification     string
	DisableSwitchTemplateInFrontend string
	EnableSubscription              string
	SyncServerSubscription          string
	EnableCurrencyConversion        string
	ShowMonthlyPrice                string
	CurrencyProvider                string
	CurrencyAPIKey                  string
	BaseCurrency                    string
	DisableOauthLogin               string
	DisablePasswordLogin            string
}

const (
	twoFactorSetupCachePrefix = "totp_setup_"
	twoFactorSetupTTL         = 10 * time.Minute
)

// validateSettingChangeTwoFactor 校验安全敏感操作的动态验证码；required 为 false 或未启用双重验证时直接放行。
func validateSettingChangeTwoFactor(required bool, secret, code string) string {
	if !required || secret == "" {
		return ""
	}
	if strings.TrimSpace(code) == "" {
		return "Please enter your two-factor verification code"
	}
	if !totp.Validate(secret, code, 1) {
		return "Invalid two-factor verification code, please try again"
	}
	return ""
}

// verifySessionTwoFactor 校验当前会话提交的动态验证码，与敏感操作授权共用每会话试错计数，
// 防止被盗会话绕开授权页的次数限制、借其他需要验证码的接口持续猜码。通过时返回空字符串。
func verifySessionTwoFactor(c *gin.Context, code string) string {
	if mygin.TwoFactorGrantLocked(c) {
		return "Too many failed verification attempts, please log in again"
	}
	message := validateSettingChangeTwoFactor(true, singleton.Conf.Site.TwoFactorSecret, code)
	if message != "" && strings.TrimSpace(code) != "" && mygin.RecordTwoFactorGrantFailure(c) <= 0 {
		return "Too many failed verification attempts, please log in again"
	}
	return message
}

func (ma *memberAPI) updateSetting(c *gin.Context) {
	var sf settingForm
	if err := c.ShouldBind(&sf); err != nil {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid request: %s", err))
		return
	}

	if _, yes := model.Themes[sf.Theme]; !yes {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Frontend theme does not exist: %s", sf.Theme))
		return
	}

	if _, yes := model.DashboardThemes[sf.DashboardTheme]; !yes {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Dashboard theme does not exist: %s", sf.DashboardTheme))
		return
	}

	if !utils.IsFileExists("resource/template/theme-"+sf.Theme+"/home.html") && !resource.IsTemplateFileExist("template/theme-"+sf.Theme+"/home.html") {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid frontend theme files: %s", sf.Theme))
		return
	}

	if !utils.IsFileExists("resource/template/dashboard-"+sf.DashboardTheme+"/setting.html") && !resource.IsTemplateFileExist("template/dashboard-"+sf.DashboardTheme+"/setting.html") {
		writeAPIError(c, http.StatusBadRequest, fmt.Sprintf("Invalid dashboard theme files: %s", sf.DashboardTheme))
		return
	}

	disableOauthLogin := sf.DisableOauthLogin == "on"
	disablePasswordLogin := sf.DisablePasswordLogin == "on"

	// ===== 计算新的管理员密码 =====
	// 禁用密码登录或密码留空 → 清空；"********" 表示未修改；否则校验并生成新哈希
	adminPassword := singleton.Conf.Site.AdminPassword
	switch {
	case disablePasswordLogin || sf.Password == "":
		adminPassword = ""
	case sf.Password == "********":
		// 密码未修改，保持原哈希
	default:
		if err := utils.ValidateAdminPassword(sf.Password); err != nil {
			writeAPIError(c, http.StatusBadRequest, err.Error())
			return
		}
		if bcrypt.CompareHashAndPassword([]byte(adminPassword), []byte(sf.Password)) != nil {
			hash, err := bcrypt.GenerateFromPassword([]byte(sf.Password), utils.BcryptCost)
			if err != nil {
				writeAPIError(c, http.StatusInternalServerError, "Failed to hash password, please try again later")
				return
			}
			adminPassword = string(hash)
		}
	}
	passwordChanged := singleton.Conf.Site.AdminPassword != adminPassword
	// 管理员名单与自定义代码属于安全敏感字段：被盗会话或 CSRF 可借修改
	// OAuth 管理员白名单植入后门身份，或借自定义代码注入持久 XSS，
	// 变更时与改密码一样要求动态验证码。
	sensitiveSettingChanged := singleton.Conf.Site.CustomCode != sf.CustomCode ||
		singleton.Conf.Site.CustomCodeDashboard != sf.CustomCodeDashboard ||
		singleton.Conf.Oauth2.Admin != sf.Admin
	if (passwordChanged || sensitiveSettingChanged) && singleton.Conf.TwoFactorActive() {
		if !allowAuthRateLimitedCheck(c) {
			writeAPIError(c, http.StatusTooManyRequests, "Too many requests, please try again later")
			return
		}
		if message := verifySessionSecondFactor(c, sf.TwoFactorCode, sf.PasskeyAssertion); message != "" {
			auditReason := "Admin password change failed"
			if !passwordChanged {
				auditReason = "Admin security setting change failed"
			}
			audit.Record(c, audit.TypeSecurity, auditReason, "invalid two-factor code")
			statusCode := http.StatusUnauthorized
			if mygin.TwoFactorGrantLocked(c) {
				statusCode = http.StatusForbidden
			} else if strings.TrimSpace(sf.TwoFactorCode) == "" && strings.TrimSpace(sf.PasskeyAssertion) == "" {
				statusCode = http.StatusBadRequest
			}
			writeAPIError(c, statusCode, message)
			return
		}
	}

	// ===== 校验登录方式 =====
	// 管理员用户名列表是密码登录与 OAuth 登录共用的白名单，任何模式下都必填
	hasAdminList := false
	for _, admin := range strings.Split(sf.Admin, ",") {
		if strings.TrimSpace(admin) != "" {
			hasAdminList = true
			break
		}
	}
	var loginErr string
	switch {
	case !hasAdminList:
		loginErr = "At least one admin username must be configured"
	case disableOauthLogin && disablePasswordLogin:
		loginErr = "At least one login method must be enabled"
	case !disablePasswordLogin && adminPassword == "":
		loginErr = "Admin password must be set when password login is enabled"
	// 与启动时读取配置的校验一致：OAuth 未配置完整却启用 OAuth 登录，保存后下次启动会直接退出
	case !disableOauthLogin && (singleton.Conf.Oauth2.Type == "" || singleton.Conf.Oauth2.ClientID == "" || singleton.Conf.Oauth2.ClientSecret == ""):
		loginErr = "OAuth is not configured and cannot be enabled"
	}
	if loginErr != "" {
		writeAPIError(c, http.StatusBadRequest, loginErr)
		return
	}

	oldConf := *singleton.Conf
	enableCurrencyConversion := sf.EnableCurrencyConversion == "on"
	currencyProvider := strings.ToLower(strings.TrimSpace(sf.CurrencyProvider))
	if currencyProvider == "" {
		currencyProvider = oldConf.CurrencyProvider
		if currencyProvider == "" {
			currencyProvider = "frankfurter"
		}
	}
	if currencyProvider != "fixer" && currencyProvider != "apilayer" && currencyProvider != "frankfurter" {
		writeAPIError(c, http.StatusBadRequest, "Unsupported currency conversion provider")
		return
	}
	baseCurrency := strings.ToUpper(strings.TrimSpace(sf.BaseCurrency))
	if baseCurrency == "" {
		baseCurrency = oldConf.BaseCurrency
		if baseCurrency == "" {
			baseCurrency = "USD"
		}
	}
	if !model.IsSupportedCurrency(baseCurrency) {
		writeAPIError(c, http.StatusBadRequest, "Unsupported base currency")
		return
	}
	currencyAPIKey := strings.TrimSpace(sf.CurrencyAPIKey)
	if currencyAPIKey == "********" {
		currencyAPIKey = oldConf.CurrencyAPIKey
	}
	if enableCurrencyConversion && currencyProvider != "frankfurter" && currencyAPIKey == "" {
		writeAPIError(c, http.StatusBadRequest, "API key is required when currency conversion is enabled")
		return
	}

	singleton.Conf.Language = sf.Language
	singleton.Conf.UseExternalGeoIP = sf.UseExternalGeoIP == "on"
	singleton.Conf.EnableIPChangeNotification = sf.EnableIPChangeNotification == "on"
	singleton.Conf.EnablePlainIPInNotification = sf.EnablePlainIPInNotification == "on"
	singleton.Conf.DisableSwitchTemplateInFrontend = sf.DisableSwitchTemplateInFrontend == "on"
	singleton.Conf.EnableSubscription = sf.EnableSubscription == "on"
	singleton.Conf.SyncServerSubscription = sf.SyncServerSubscription == "on"
	singleton.Conf.EnableCurrencyConversion = enableCurrencyConversion
	singleton.Conf.ShowMonthlyPrice = sf.ShowMonthlyPrice == "on"
	singleton.Conf.CurrencyProvider = currencyProvider
	singleton.Conf.CurrencyAPIKey = currencyAPIKey
	singleton.Conf.BaseCurrency = baseCurrency
	singleton.Conf.Oauth2.DisableOauthLogin = disableOauthLogin
	singleton.Conf.Site.DisablePasswordLogin = disablePasswordLogin
	singleton.Conf.Cover = sf.Cover
	singleton.Conf.GRPCHost = sf.GRPCHost
	singleton.Conf.GRPCDiscoverKey = sf.GRPCDiscoverKey
	singleton.Conf.IgnoredIPNotification = sf.IgnoredIPNotification
	singleton.Conf.IPChangeNotificationTag = sf.IPChangeNotificationTag
	singleton.Conf.Site.Brand = sf.Title
	singleton.Conf.Site.Theme = sf.Theme
	singleton.Conf.Site.DashboardTheme = sf.DashboardTheme
	singleton.Conf.Site.CustomCode = sf.CustomCode
	singleton.Conf.Site.CustomCodeDashboard = sf.CustomCodeDashboard
	singleton.Conf.DNSServers = sf.CustomNameservers
	singleton.Conf.Site.ViewPassword = sf.ViewPassword
	singleton.Conf.Oauth2.Admin = sf.Admin
	// 保证NotificationTag不为空
	if singleton.Conf.IPChangeNotificationTag == "" {
		singleton.Conf.IPChangeNotificationTag = "default"
	}

	if passwordChanged {
		singleton.Conf.Site.AdminPassword = adminPassword
	}

	if err := singleton.Conf.Save(); err != nil {
		*singleton.Conf = oldConf
		writeAPIError(c, http.StatusInternalServerError, fmt.Sprintf("Failed to save settings: %s", err))
		return
	}
	if oldConf.CurrencyProvider != singleton.Conf.CurrencyProvider || oldConf.CurrencyAPIKey != singleton.Conf.CurrencyAPIKey {
		if err := singleton.DB.Delete(&model.CurrencySnapshot{}, model.CurrentCurrencySnapshotID).Error; err != nil {
			log.Printf("BEACON>> clear currency snapshot after settings update failed: %v", err)
		}
	}
	if !oldConf.EnableSubscription && singleton.Conf.EnableSubscription {
		go singleton.CheckExpirationReminders()
	}
	if singleton.Conf.EnableSubscription && singleton.Conf.EnableCurrencyConversion &&
		(!oldConf.EnableCurrencyConversion || oldConf.CurrencyProvider != singleton.Conf.CurrencyProvider ||
			oldConf.CurrencyAPIKey != singleton.Conf.CurrencyAPIKey || oldConf.BaseCurrency != singleton.Conf.BaseCurrency) {
		go func() {
			if err := singleton.RefreshCurrencyRates(); err != nil {
				log.Printf("BEACON>> refresh currency rates after settings update failed: %v", err)
			}
		}()
	}

	if passwordChanged {
		singleton.DB.Unscoped().Where("1 = 1").Delete(&model.User{})
		mygin.ClearSessionCookies(c)
		audit.Record(c, audit.TypeAuth, "Logout", "all sessions revoked due to admin password change")
	}
	// 管理员名单是密码 / OAuth 超管身份的来源（通行密钥不受名单约束，免密登录会话用添加者，不在名单时取名单首个管理员）：
	// 名单移除后立即撤销不再属于名单的超管会话，
	// 防止被移除（或被盗）的旧会话在自然过期前保留完整超管权限。
	// 与登录侧一致按忽略大小写、去除首尾空格比较；改密码分支已全量清空时此处为空操作。
	if oldConf.Oauth2.Admin != singleton.Conf.Oauth2.Admin {
		keep := make(map[string]struct{})
		for _, name := range strings.Split(singleton.Conf.Oauth2.Admin, ",") {
			if name = strings.TrimSpace(name); name != "" {
				keep[strings.ToLower(name)] = struct{}{}
			}
		}
		var logins []string
		singleton.DB.Model(&model.User{}).Where("super_admin = ?", true).Distinct().Pluck("login", &logins)
		var removedAdmins []string
		for _, login := range logins {
			if _, ok := keep[strings.ToLower(strings.TrimSpace(login))]; !ok {
				removedAdmins = append(removedAdmins, login)
			}
		}
		if len(removedAdmins) > 0 {
			singleton.DB.Unscoped().Where("super_admin = ? AND login IN ?", true, removedAdmins).Delete(&model.User{})
			audit.Record(c, audit.TypeAuth, "Logout", "sessions revoked for removed admins: "+strings.Join(removedAdmins, ", "))
		}
	}
	// 更新系统语言
	singleton.InitLocalizer()
	// 更新DNS服务器
	singleton.OnNameserverUpdate()
	if err := geoip.ReloadExternal(singleton.Conf.UseExternalGeoIP); err != nil {
		log.Printf("BEACON>> GeoIP reload failed: %v", err)
	}
	c.JSON(http.StatusOK, model.Response{
		Code: http.StatusOK,
	})
	settingIn := audit.SettingChangeInput{
		Title:                           sf.Title,
		Admin:                           sf.Admin,
		Language:                        sf.Language,
		Theme:                           sf.Theme,
		DashboardTheme:                  sf.DashboardTheme,
		CustomCodeChanged:               oldConf.Site.CustomCode != sf.CustomCode,
		CustomCodeDashboardChanged:      oldConf.Site.CustomCodeDashboard != sf.CustomCodeDashboard,
		ViewPasswordChanged:             oldConf.Site.ViewPassword != sf.ViewPassword,
		CustomNameservers:               sf.CustomNameservers,
		UseExternalGeoIP:                sf.UseExternalGeoIP == "on",
		EnableIPChangeNotification:      sf.EnableIPChangeNotification == "on",
		EnablePlainIPInNotification:     sf.EnablePlainIPInNotification == "on",
		DisableSwitchTemplateInFrontend: sf.DisableSwitchTemplateInFrontend == "on",
		EnableSubscription:              sf.EnableSubscription == "on",
		SyncServerSubscription:          sf.SyncServerSubscription == "on",
		EnableCurrencyConversion:        enableCurrencyConversion,
		CurrencyProvider:                currencyProvider,
		BaseCurrency:                    baseCurrency,
		CurrencyAPIKeyChanged:           oldConf.CurrencyAPIKey != currencyAPIKey,
		DisableOauthLogin:               disableOauthLogin,
		DisablePasswordLogin:            disablePasswordLogin,
		GRPCHost:                        sf.GRPCHost,
		GRPCDiscoverKey:                 sf.GRPCDiscoverKey,
		Cover:                           sf.Cover,
		IgnoredIPNotification:           sf.IgnoredIPNotification,
		IPChangeNotificationTag:         singleton.Conf.IPChangeNotificationTag,
		PasswordChanged:                 passwordChanged,
	}
	if detail := audit.BuildSecuritySettingDetail(&oldConf, settingIn); detail != "" {
		audit.Record(c, audit.TypeSecurity, "Security settings updated", detail)
	}
	if detail := audit.BuildConfigSettingDetail(&oldConf, settingIn); detail != "" {
		audit.Record(c, audit.TypeConfig, "Settings updated", detail)
	}
}

func (ma *memberAPI) updateGeoIP(c *gin.Context) {
	if err := geoip.Update(); err != nil {
		writeAPIError(c, http.StatusBadGateway, err.Error())
		return
	}
	if err := geoip.ReloadExternal(singleton.Conf.UseExternalGeoIP); err != nil {
		log.Printf("BEACON>> GeoIP reload failed: %v", err)
	}
	audit.Record(c, audit.TypeConfig, "GeoIP database updated", "GeoIP database updated")
	c.JSON(http.StatusOK, model.Response{
		Code: http.StatusOK,
	})
}

func (ma *memberAPI) listLogs(c *gin.Context) {
	audit.PruneExcess()
	typ := c.Query("type")
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 200 {
		limit = 50
	}

	q := singleton.DB.Model(&model.AuditLog{})
	if typ != "" && typ != "all" {
		q = q.Where("type = ?", typ)
	}
	var total int64
	q.Count(&total)

	var logs []model.AuditLog
	q.Order("created_at DESC").Offset((page - 1) * limit).Limit(limit).Find(&logs)

	c.JSON(http.StatusOK, model.Response{
		Code: http.StatusOK,
		Result: gin.H{
			"logs":  logs,
			"total": total,
			"page":  page,
			"limit": limit,
			"types": audit.TypeOptions(),
		},
	})
}

func (ma *memberAPI) totp(c *gin.Context) {
	var req struct {
		Operation string `json:"operation"`
		SetupID   string `json:"setupId"`
		Code      string `json:"code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeAPIError(c, http.StatusBadRequest, err.Error())
		return
	}
	req.Operation = strings.TrimSpace(req.Operation)
	req.SetupID = strings.TrimSpace(req.SetupID)
	req.Code = strings.TrimSpace(req.Code)

	switch req.Operation {
	case "bind":
		if !singleton.Conf.LoginAvailable() {
			writeAPIError(c, http.StatusBadRequest, "Please enable at least one login method first")
			return
		}
		if singleton.Conf.TwoFactorActive() {
			writeAPIError(c, http.StatusConflict, "Two-factor authentication is already enabled")
			return
		}
		secret, err := totp.GenerateSecret()
		if err != nil {
			writeAPIError(c, http.StatusInternalServerError, "Failed to generate secret, please try again later")
			return
		}
		setupID, err := utils.GenerateRandomString(24)
		if err != nil {
			writeAPIError(c, http.StatusInternalServerError, "Failed to generate setup session, please try again later")
			return
		}
		singleton.Cache.Set(twoFactorSetupCachePrefix+setupID, secret, twoFactorSetupTTL)
		issuer := singleton.Conf.Site.Brand
		if issuer == "" {
			issuer = "beacon"
		}
		otpauth := totp.BuildOTPAuthURL(issuer, "beacon", secret)
		png, err := qrcode.Encode(otpauth, qrcode.Medium, 220)
		if err != nil {
			singleton.Cache.Delete(twoFactorSetupCachePrefix + setupID)
			writeAPIError(c, http.StatusInternalServerError, "Failed to generate QR code, please try again later")
			return
		}
		c.JSON(http.StatusOK, model.Response{
			Code: http.StatusOK,
			Result: gin.H{
				"setupId": setupID,
				"qr":      "data:image/png;base64," + base64.StdEncoding.EncodeToString(png),
			},
		})

	case "confirm":
		if !singleton.Conf.LoginAvailable() {
			writeAPIError(c, http.StatusBadRequest, "Please enable at least one login method first")
			return
		}
		if singleton.Conf.TwoFactorActive() {
			writeAPIError(c, http.StatusConflict, "Two-factor authentication is already enabled")
			return
		}
		if req.SetupID == "" || req.Code == "" {
			writeAPIError(c, http.StatusBadRequest, "Please scan the QR code and enter the verification code")
			return
		}
		secretVal, ok := singleton.Cache.Get(twoFactorSetupCachePrefix + req.SetupID)
		if !ok {
			writeAPIError(c, http.StatusBadRequest, "Setup session expired, please reopen the modal")
			return
		}
		secret, ok := secretVal.(string)
		if !ok || secret == "" {
			writeAPIError(c, http.StatusBadRequest, "Invalid setup session, please reopen the modal")
			return
		}
		if !totp.Validate(secret, req.Code, 1) {
			writeAPIError(c, http.StatusUnauthorized, "Invalid two-factor verification code, please try again")
			return
		}
		singleton.Cache.Delete(twoFactorSetupCachePrefix + req.SetupID)
		singleton.Conf.Site.TwoFactorSecret = secret
		if err := singleton.Conf.Save(); err != nil {
			singleton.Conf.Site.TwoFactorSecret = ""
			writeAPIError(c, http.StatusInternalServerError, fmt.Sprintf("Failed to save settings: %s", err))
			return
		}
		mygin.ResetTwoFactorGrants()
		c.JSON(http.StatusOK, model.Response{
			Code:    http.StatusOK,
			Message: "Two-factor authentication enabled",
		})
		audit.Record(c, audit.TypeSecurity, "Two-factor enabled", "TOTP binding confirmed and saved to site config")

	case "unbind":
		if !singleton.Conf.TwoFactorActive() {
			writeAPIError(c, http.StatusBadRequest, "Two-factor authentication is not enabled")
			return
		}
		// 关闭二次验证需先用当前 TOTP 码二次确认（修复会话被盗即可直接关闭 2FA 的缺口）。
		// 与开启时的 confirm 一致，要求输入当前有效的双重验证码。
		if req.Code == "" {
			writeAPIError(c, http.StatusBadRequest, "Please enter your two-factor verification code")
			return
		}
		// 限速防止持有被盗会话暴力猜 6 位码关闭 2FA；被限速的请求不写审计。
		if !allowAuthRateLimitedCheck(c) {
			writeAPIError(c, http.StatusTooManyRequests, "Too many requests, please try again later")
			return
		}
		if message := verifySessionTwoFactor(c, req.Code); message != "" {
			audit.Record(c, audit.TypeSecurity, "Two-factor disable failed", "invalid two-factor code on unbind")
			statusCode := http.StatusUnauthorized
			if mygin.TwoFactorGrantLocked(c) {
				statusCode = http.StatusForbidden
			}
			writeAPIError(c, statusCode, message)
			return
		}
		oldSecret := singleton.Conf.Site.TwoFactorSecret
		singleton.Conf.Site.TwoFactorSecret = ""
		if err := singleton.Conf.Save(); err != nil {
			singleton.Conf.Site.TwoFactorSecret = oldSecret
			writeAPIError(c, http.StatusInternalServerError, fmt.Sprintf("Failed to save settings: %s", err))
			return
		}
		mygin.ResetTwoFactorGrants()
		c.JSON(http.StatusOK, model.Response{
			Code:    http.StatusOK,
			Message: "Two-factor authentication disabled",
		})
		audit.Record(c, audit.TypeSecurity, "Two-factor disabled", "TOTP secret removed from site config")

	case "grant":
		ma.totpGrant(c, req.Code)

	default:
		writeAPIError(c, http.StatusBadRequest, "Unknown operation")
	}
}

func (ma *memberAPI) batchDeleteServer(c *gin.Context) {
	var servers []uint64
	if err := c.ShouldBindJSON(&servers); err != nil {
		writeAPIError(c, http.StatusBadRequest, err.Error())
		return
	}
	serverDetails := make([]string, len(servers))
	for i, id := range servers {
		serverDetails[i] = serverAuditLabel(id)
	}
	if err := singleton.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Unscoped().Delete(&model.Server{}, "id in (?)", servers).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Delete(&model.MonitorHistory{}, "server_id in (?)", servers).Error; err != nil {
			return err
		}
		return nil
	}); err != nil {
		writeAPIError(c, http.StatusInternalServerError, fmt.Sprintf("Database error: %s", err))
		return
	}
	for i := 0; i < len(servers); i++ {
		id := servers[i]
		onServerDeleteWithTaskClose(id)
	}
	singleton.ReSortServer()
	for _, detail := range serverDetails {
		audit.Record(c, audit.TypeConfig, "Server deleted", detail)
	}
	c.JSON(http.StatusOK, model.Response{
		Code: http.StatusOK,
	})
}

func serverAuditLabel(id uint64) string {
	singleton.ServerLock.RLock()
	s := singleton.ServerList[id]
	singleton.ServerLock.RUnlock()
	if s != nil {
		return fmt.Sprintf("server: %s (ID %d)", s.Name, id)
	}
	var row model.Server
	if err := singleton.DB.Select("name").First(&row, id).Error; err == nil && row.Name != "" {
		return fmt.Sprintf("server: %s (ID %d)", row.Name, id)
	}
	return fmt.Sprintf("server ID %d", id)
}

func onServerDeleteWithTaskClose(id uint64) {
	singleton.ServerLock.RLock()
	server := singleton.ServerList[id]
	singleton.ServerLock.RUnlock()
	if server == nil {
		return
	}
	if server.TaskCloseLock != nil {
		server.TaskCloseLock.Lock()
		defer server.TaskCloseLock.Unlock()
	}

	singleton.ServerLock.Lock()
	defer singleton.ServerLock.Unlock()
	if singleton.ServerList[id] != server {
		return
	}
	model.CloseTaskChan(server.TaskClose)
	server.TaskClose = nil
	server.TaskStream = nil
	onServerDelete(id)
}

func onServerDelete(id uint64) {
	server := singleton.ServerList[id]
	if server == nil {
		return
	}
	tag := server.Tag
	delete(singleton.SecretToID, server.Secret)
	delete(singleton.ServerList, id)
	index := -1
	for i := 0; i < len(singleton.ServerTagToIDList[tag]); i++ {
		if singleton.ServerTagToIDList[tag][i] == id {
			index = i
			break
		}
	}
	if index > -1 {

		singleton.ServerTagToIDList[tag] = append(singleton.ServerTagToIDList[tag][:index], singleton.ServerTagToIDList[tag][index+1:]...)
		if len(singleton.ServerTagToIDList[tag]) == 0 {
			delete(singleton.ServerTagToIDList, tag)
		}
	}

	singleton.AlertsLock.Lock()
	for i := 0; i < len(singleton.Alerts); i++ {
		if singleton.AlertsCycleTransferStatsStore[singleton.Alerts[i].ID] != nil {
			delete(singleton.AlertsCycleTransferStatsStore[singleton.Alerts[i].ID].ServerName, id)
			delete(singleton.AlertsCycleTransferStatsStore[singleton.Alerts[i].ID].Transfer, id)
			delete(singleton.AlertsCycleTransferStatsStore[singleton.Alerts[i].ID].NextUpdate, id)
		}
	}
	singleton.AlertsLock.Unlock()

	singleton.DB.Unscoped().Delete(&model.Transfer{}, "server_id = ?", id)
}
