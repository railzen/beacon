package mygin

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/railzen/beacon/model"
	"github.com/railzen/beacon/service/singleton"
)

type AuthorizeOption struct {
	GuestOnly  bool
	MemberOnly bool
	IsPage     bool
	AllowAPI   bool
	Msg        string
	Redirect   string
	Btn        string
}

func Authorize(opt AuthorizeOption) func(*gin.Context) {
	return func(c *gin.Context) {
		var code = http.StatusUnauthorized
		title := "Unauthorized"
		msg := opt.Msg
		if opt.GuestOnly {
			code = http.StatusBadRequest
			title = "Access Denied"
			if msg == "" {
				msg = "Already logged in"
			}
		} else if msg == "" {
			msg = "Authentication required"
		}

		commonErr := ErrInfo{
			Title: title,
			Code:  code,
			Msg:   msg,
			Link:  opt.Redirect,
			Btn:   opt.Btn,
		}
		var isLogin bool

		// 用户鉴权：会话只从 Cookie 读取（库内为哈希）
		token, _ := c.Cookie(singleton.Conf.Site.CookieName)
		token = strings.TrimSpace(token)
		if token != "" {
			if user, err := model.FindUserBySessionToken(singleton.DB, token); err == nil && user.TokenExpired.After(time.Now().UTC()) {
				isLogin = true
				c.Set(model.CtxKeyAuthorizedUser, user)
			}
		}

		// API Token 鉴权：只计算请求明文的摘要，并查询摘要索引。
		if !isLogin && opt.AllowAPI {
			if apiToken, ok := singleton.FindAPIToken(strings.TrimSpace(c.GetHeader("Authorization"))); ok {
				isLogin = true
				apiUser := model.User{
					Common:     model.Common{ID: apiToken.UserID},
					Login:      "ApiUser",
					Name:       "ApiUser",
					SuperAdmin: false,
				}
				c.Set(model.CtxKeyAuthorizedUser, &apiUser)
			}
		}

		// 已登录且只能游客访问
		if isLogin && opt.GuestOnly {
			ShowErrorPage(c, commonErr, opt.IsPage)
			return
		}

		// 未登录且需要登录
		if !isLogin && opt.MemberOnly {
			ShowErrorPage(c, commonErr, opt.IsPage)
			return
		}
	}
}

// BlockIfNotSuperAdmin 拒绝未登录或非超级管理员，返回 true 表示已拒绝并已写入响应。
func BlockIfNotSuperAdmin(c *gin.Context, isPage bool) bool {
	u, ok := c.Get(model.CtxKeyAuthorizedUser)
	if !ok {
		ShowErrorPage(c, ErrInfo{
			Code:  http.StatusUnauthorized,
			Title: "Unauthorized",
			Msg:   "Authentication required",
			Link:  "/login",
			Btn:   "Login",
		}, isPage)
		return true
	}
	user, ok := u.(*model.User)
	if !ok || !user.SuperAdmin {
		ShowErrorPage(c, ErrInfo{
			Code:  http.StatusForbidden,
			Title: "Forbidden",
			Msg:   "Permission denied",
			Link:  "/",
			Btn:   "Back to Home",
		}, isPage)
		return true
	}
	return false
}

// RequireSuperAdmin 中间件：仅允许超级管理员访问。
func RequireSuperAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		if BlockIfNotSuperAdmin(c, false) {
			return
		}
		c.Next()
	}
}

// CookieSecure 判断当前请求是否经 HTTPS 到达（直连 TLS 或反代 X-Forwarded-Proto）。
// 纯 HTTP 部署返回 false，不影响 Cookie 读写。
func CookieSecure(c *gin.Context) bool {
	if c.Request.TLS != nil {
		return true
	}
	proto := c.GetHeader("X-Forwarded-Proto")
	if proto == "" {
		return false
	}
	if idx := strings.Index(proto, ","); idx >= 0 {
		proto = proto[:idx]
	}
	return strings.EqualFold(strings.TrimSpace(proto), "https")
}

// ClearSessionCookies 清除认证与 CSRF Cookie
func ClearSessionCookies(c *gin.Context) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(singleton.Conf.Site.CookieName, "", -1, "/", "", CookieSecure(c), true)
	c.SetSameSite(http.SameSiteStrictMode)
	c.SetCookie(CSRFCookieName, "", -1, "/", "", CookieSecure(c), false)
}
