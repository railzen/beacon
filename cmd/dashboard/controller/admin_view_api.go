package controller

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/railzen/beacon/model"
	"github.com/railzen/beacon/pkg/audit"
	"github.com/railzen/beacon/pkg/geoip"
	"github.com/railzen/beacon/service/singleton"
)

func serveAdminInstall(c *gin.Context) {
	port := singleton.Conf.GRPCPort
	if singleton.Conf.ProxyGRPCPort != 0 {
		port = singleton.Conf.ProxyGRPCPort
	}
	writeAPI(c, gin.H{
		"grpcHost":              singleton.Conf.GRPCHost,
		"grpcPort":              singleton.Conf.GRPCPort,
		"proxyGRPCPort":         singleton.Conf.ProxyGRPCPort,
		"effectivePort":         port,
		"tls":                   singleton.Conf.TLS,
		"disableCommandExecute": singleton.Conf.DisableCommandExecuteInInstall,
		"discoverKey":           singleton.Conf.GRPCDiscoverKey,
		"siteLanguage":          singleton.Conf.Language,
		"twoFactor":             singleton.Conf.TwoFactorActive(),
		"passkey":               singleton.PasskeyEnabled(),
		"enableSubscription":    singleton.Conf.EnableSubscription,
		"passwordLoginActive":   singleton.Conf.PasswordLoginActive(),
	})
}

func serveAdminServers(c *gin.Context) {
	singleton.SortedServerLock.RLock()
	defer singleton.SortedServerLock.RUnlock()
	rows := make([]gin.H, 0, len(singleton.SortedServerList))
	for _, server := range singleton.SortedServerList {
		if server == nil {
			continue
		}
		ip, country, version := "", "", ""
		if server.Host != nil {
			ip = server.Host.IP
			country = server.Host.CountryCode
			version = server.Host.Version
		}
		if country == "" {
			country = "un"
		}
		rows = append(rows, gin.H{
			"ID":              server.ID,
			"Name":            server.Name,
			"Secret":          server.Secret,
			"DisplayIndex":    server.DisplayIndex,
			"Tag":             server.Tag,
			"Note":            server.Note,
			"PublicNote":      server.PublicNote,
			"Link":            server.Link,
			"HideForGuest":    server.HideForGuest,
			"EnableDDNS":      server.EnableDDNS,
			"DDNSProfilesRaw": server.DDNSProfilesRaw,
			"IP":              ip,
			"CountryCode":     country,
			"Version":         version,
			"ShowCountryFlag": server.ShowCountryFlag(),
		})
	}
	writeAPI(c, gin.H{"servers": rows})
}

func serveAdminMonitors(c *gin.Context) {
	writeAPI(c, gin.H{"monitors": singleton.ServiceSentinelShared.Monitors()})
}

func serveAdminCrons(c *gin.Context) {
	var crons []model.Cron
	singleton.DB.Find(&crons)
	rows := make([]gin.H, 0, len(crons))
	for i := range crons {
		rows = append(rows, gin.H{
			"cron":             crons[i],
			"lastExecutedText": crons[i].LastExecutedAt.In(singleton.Loc).Format("01/02/2006 15:04:05"),
		})
	}
	writeAPI(c, gin.H{"crons": rows})
}

func serveAdminNotifications(c *gin.Context) {
	var nf []model.Notification
	singleton.DB.Find(&nf)
	for i := range nf {
		if nf[i].TelegramToken != "" {
			nf[i].TelegramToken = "********"
		}
		if nf[i].SMTPPassword != "" {
			nf[i].SMTPPassword = "********"
		}
	}
	var ar []model.AlertRule
	singleton.DB.Find(&ar)
	standard := make([]model.AlertRule, 0, len(ar))
	expiration := make([]model.AlertRule, 0)
	subscription := make([]model.AlertRule, 0)
	for _, rule := range ar {
		switch {
		case rule.IsSubscriptionExpirationRule():
			if singleton.Conf.EnableSubscription {
				subscription = append(subscription, rule)
			}
		case rule.IsExpirationRule():
			expiration = append(expiration, rule)
		default:
			standard = append(standard, rule)
		}
	}
	writeAPI(c, gin.H{
		"notifications":               nf,
		"alertRules":                  alertViews(standard, "standard"),
		"expirationRules":             alertViews(expiration, "expiration"),
		"subscriptionExpirationRules": alertViews(subscription, "subscription"),
	})
}

func alertViews(rules []model.AlertRule, kind string) []gin.H {
	rows := make([]gin.H, 0, len(rules))
	for i := range rules {
		rule := rules[i]
		rows = append(rows, gin.H{
			"rule":      rule,
			"kind":      kind,
			"daily":     rule.ExpirationDailyReminder(),
			"advance":   rule.ExpirationAdvanceDays(),
			"cover":     rule.ExpirationCover(),
			"serverIds": rule.ExpirationServerIDs(),
		})
	}
	return rows
}

func serveAdminDDNS(c *gin.Context) {
	var data []model.DDNSProfile
	singleton.DB.Find(&data)
	rows := make([]gin.H, 0, len(data))
	for i := range data {
		rows = append(rows, gin.H{
			"profile":  data[i],
			"provider": model.ProviderMap[data[i].Provider],
		})
	}
	writeAPI(c, gin.H{
		"ddns":         rows,
		"providerList": model.ProviderList,
	})
}

func serveAdminNAT(c *gin.Context) {
	var data []model.NAT
	singleton.DB.Find(&data)
	writeAPI(c, gin.H{"nat": data})
}

func serveAdminTokens(c *gin.Context) {
	singleton.ApiLock.RLock()
	defer singleton.ApiLock.RUnlock()
	res := make([]gin.H, 0, len(singleton.ApiTokenList))
	for _, item := range singleton.ApiTokenList {
		if item == nil {
			continue
		}
		res = append(res, gin.H{"token": item.Token, "note": item.Note})
	}
	writeAPI(c, gin.H{"tokens": res})
}

func serveAdminSubscriptions(c *gin.Context) {
	if !singleton.Conf.EnableSubscription {
		c.JSON(http.StatusOK, model.Response{Code: http.StatusNotFound, Message: "订阅管理未启用"})
		return
	}
	rows := loadSubscriptionViews()
	out := make([]gin.H, 0, len(rows))
	for _, row := range rows {
		var form json.RawMessage = json.RawMessage(row.FormData())
		var server json.RawMessage
		if len(row.ServerData) > 0 {
			server = json.RawMessage(row.ServerData)
		}
		out = append(out, gin.H{
			"id":             row.ID,
			"name":           row.Name,
			"group":          row.Group,
			"endDate":        row.EndDate,
			"remainingDays":  row.RemainingDays,
			"hasEndDate":     row.HasEndDate,
			"lifetime":       row.Lifetime,
			"enabled":        row.Enabled,
			"manual":         row.Manual,
			"server":         row.Server,
			"link":           row.Link,
			"note":           row.Note,
			"displayIndex":   row.DisplayIndex,
			"displayAmount":  row.DisplayAmount,
			"displayUnit":    row.DisplayUnit,
			"originalAmount": row.OriginalAmount,
			"originalUnit":   row.OriginalUnit,
			"price":          row.Price,
			"currency":       row.Currency,
			"priceUnitKey":   subscriptionPriceUnitKey(row.PriceUnit, row.Lifetime),
			"priceUnitLabel": row.PriceUnitLabel,
			"hasCost":        row.HasCost,
			"monthlyCost":    row.MonthlyCost,
			"yearlyCost":     row.YearlyCost,
			"costCurrency":   row.CostCurrency,
			"costReason":     row.CostReason,
			"form":           form,
			"serverData":     server,
		})
	}
	writeAPI(c, gin.H{
		"subscriptions":            out,
		"showMonthlyPrice":         singleton.Conf.ShowMonthlyPrice,
		"enableCurrencyConversion": singleton.Conf.EnableCurrencyConversion,
		"baseCurrency":             singleton.Conf.BaseCurrency,
		"currencies":               model.SortedCurrencies(),
	})
}

func subscriptionPriceUnitKey(unit string, lifetime bool) string {
	if lifetime || model.IsLifetimeSubscriptionCycle(unit) {
		return "PNELifetime"
	}
	switch model.SubscriptionCycleMonths(unit) {
	case 1:
		return "PNECycleMonthly"
	case 3:
		return "PNECycleQuarterly"
	case 6:
		return "PNECycleHalfYear"
	case 12:
		return "PNECycleYearly"
	case 24:
		return "BillingCycleTwoYears"
	case 36:
		return "BillingCycleThreeYears"
	case 60:
		return "BillingCycleFiveYears"
	default:
		return ""
	}
}

func serveAdminLogs(c *gin.Context) {
	audit.PruneExcess()
	filterType := c.Query("type")
	if filterType == "" {
		filterType = "all"
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	q := singleton.DB.Model(&model.AuditLog{})
	if filterType != "all" {
		q = q.Where("type = ?", filterType)
	}
	var total int64
	q.Count(&total)
	totalPages := int((total + int64(audit.PageSize) - 1) / int64(audit.PageSize))
	if totalPages < 1 {
		totalPages = 1
	}
	if page > totalPages {
		page = totalPages
	}
	var logs []model.AuditLog
	q.Order("created_at DESC").Offset((page - 1) * audit.PageSize).Limit(audit.PageSize).Find(&logs)
	rows := make([]gin.H, 0, len(logs))
	for _, item := range logs {
		rows = append(rows, gin.H{
			"time":    item.CreatedAt.In(singleton.Loc).Format("2006/01/02 15:04:05"),
			"type":    item.Type,
			"typeKey": logTypeMessageID(item.Type),
			"action":  item.Action,
			"detail":  item.Detail,
			"ip":      item.IP,
		})
	}
	writeAPI(c, gin.H{
		"logs":       rows,
		"total":      total,
		"filterType": filterType,
		"page":       page,
		"totalPages": totalPages,
		"pageSize":   audit.PageSize,
		"hasPrev":    page > 1,
		"hasNext":    page < totalPages,
		"prevPage":   page - 1,
		"nextPage":   page + 1,
	})
}

func logTypeMessageID(typ string) string {
	switch typ {
	case audit.TypeAuth:
		return "LogTypeAuth"
	case audit.TypeSecurity:
		return "LogTypeSecurity"
	case audit.TypeConfig:
		return "LogTypeConfig"
	case audit.TypeEvent:
		return "LogTypeEvent"
	default:
		return ""
	}
}

func serveAdminSettings(c *gin.Context) {
	geoIPUpdatedAt := ""
	if geoip.Downloaded() {
		loc, err := time.LoadLocation(singleton.Conf.Location)
		if err != nil {
			loc = time.Local
		}
		geoIPUpdatedAt = geoip.UpdatedAt().In(loc).Format("2006-01-02 15:04:05")
	}
	passkeys := listPasskeyViews(c)
	_, currencyRatesUpdatedAt, _ := singleton.CurrencyRateSnapshot()
	currencyUsage, currencyUsageAvailable, _ := singleton.CurrencyUsageSnapshot()
	writeAPI(c, gin.H{
		"brand":                       singleton.Conf.Site.Brand,
		"admin":                       singleton.Conf.Oauth2.Admin,
		"disableOauthLogin":           singleton.Conf.Oauth2.DisableOauthLogin,
		"disablePasswordLogin":        singleton.Conf.Site.DisablePasswordLogin,
		"hasAdminPassword":            singleton.Conf.Site.AdminPassword != "",
		"viewPassword":                singleton.Conf.Site.ViewPassword,
		"discoverKey":                 singleton.Conf.GRPCDiscoverKey,
		"theme":                       singleton.Conf.Site.Theme,
		"dashboardTheme":              singleton.Conf.Site.DashboardTheme,
		"language":                    singleton.Conf.Language,
		"themes":                      model.AvailableThemes(singleton.Conf.CompatAPIDisable, singleton.Conf.Site.Theme),
		"dashboardThemes":             model.DashboardThemes,
		"languages":                   model.Languages,
		"grpcHost":                    singleton.Conf.GRPCHost,
		"dnsServers":                  singleton.Conf.DNSServers,
		"useExternalGeoIP":            singleton.Conf.UseExternalGeoIP,
		"geoIPDownloaded":             geoip.Downloaded(),
		"geoIPUpdatedAt":              geoIPUpdatedAt,
		"customCode":                  singleton.Conf.Site.CustomCode,
		"customCodeDashboard":         singleton.Conf.Site.CustomCodeDashboard,
		"enableSubscription":          singleton.Conf.EnableSubscription,
		"syncServerSubscription":      singleton.Conf.SyncServerSubscription,
		"enableCurrencyConversion":    singleton.Conf.EnableCurrencyConversion,
		"showMonthlyPrice":            singleton.Conf.ShowMonthlyPrice,
		"currencies":                  model.SortedCurrencies(),
		"baseCurrency":                singleton.Conf.BaseCurrency,
		"currencyProvider":            singleton.Conf.CurrencyProvider,
		"hasCurrencyAPIKey":           singleton.Conf.CurrencyAPIKey != "",
		"currencyRatesUpdatedAt":      subscriptionDateTime(currencyRatesUpdatedAt),
		"currencyUsageAvailable":      currencyUsageAvailable,
		"currencyUsageUsed":           currencyUsage.MonthlyUsed,
		"currencyUsageLimit":          currencyUsage.MonthlyLimit,
		"enableIPChangeNotification":  singleton.Conf.EnableIPChangeNotification,
		"cover":                       singleton.Conf.Cover,
		"ignoredIPNotification":       singleton.Conf.IgnoredIPNotification,
		"ipChangeNotificationTag":     singleton.Conf.IPChangeNotificationTag,
		"enablePlainIPInNotification": singleton.Conf.EnablePlainIPInNotification,
		"disableSwitchTemplate":       singleton.Conf.DisableSwitchTemplateInFrontend,
		"compatAPIDisable":            singleton.Conf.CompatAPIDisable,
		"useTemplateHandleNoRoute":    singleton.Conf.UseTemplateHandleNoRoute,
		"twoFactorEnabled":            singleton.Conf.TwoFactorActive(),
		"passkeyEnabled":              singleton.PasskeyEnabled(),
		"passwordLoginActive":         singleton.Conf.PasswordLoginActive(),
		"passkeys":                    passkeys,
		"passkeyCount":                len(passkeys),
	})
}

func registerPublicAndAdminAPI(r gin.IRouter, admin gin.IRouter) {
	r.GET("/api/language", serveLanguageCatalog)
	r.GET("/api/language/:code", serveLanguageFile)
	r.GET("/api/public/bootstrap", servePublicBootstrap)
	r.GET("/api/public/login", servePublicLogin)

	admin.GET("/install", serveAdminInstall)
	admin.GET("/servers", serveAdminServers)
	admin.GET("/monitors", serveAdminMonitors)
	admin.GET("/crons", serveAdminCrons)
	admin.GET("/notifications", serveAdminNotifications)
	admin.GET("/ddns", serveAdminDDNS)
	admin.GET("/nat", serveAdminNAT)
	admin.GET("/tokens", serveAdminTokens)
	admin.GET("/subscriptions", serveAdminSubscriptions)
	admin.GET("/logs", serveAdminLogs)
	admin.GET("/settings", serveAdminSettings)
}
