package mygin

import (
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/railzen/beacon/service/singleton"
)

var adminPage = map[string]bool{
	"/server":       true,
	"/subscription": true,
	"/monitor":      true,
	"/setting":      true,
	"/notification": true,
	"/ddns":         true,
	"/nat":          true,
	"/cron":         true,
	"/api":          true,
	"/log":          true,
}

func CommonEnvironment(c *gin.Context, data map[string]interface{}) gin.H {
	data["MatchedPath"] = c.MustGet("MatchedPath")
	data["CustomCode"] = singleton.Conf.Site.CustomCode
	data["CustomCodeDashboard"] = singleton.Conf.Site.CustomCodeDashboard
	// 是否是管理页面
	data["IsAdminPage"] = adminPage[data["MatchedPath"].(string)]
	// 站点标题。TitleID 由前端按语言文件替换，避免把某一种语言写死在 HTML 里。
	if id, ok := data["TitleID"].(string); ok && id != "" {
		data["Title"] = "[[i18n:" + id + "]]"
	} else if _, has := data["Title"]; !has {
		data["Title"] = ""
	}
	return data
}

func RecordPath(c *gin.Context) {
	url := c.Request.URL.Path
	for _, p := range c.Params {
		url = strings.Replace(url, p.Value, ":"+p.Key, 1)
	}
	c.Set("MatchedPath", url)
}
