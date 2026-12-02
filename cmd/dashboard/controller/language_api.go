package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/railzen/beacon/model"
	"github.com/railzen/beacon/service/singleton"
)

func writeAPI(c *gin.Context, result interface{}) {
	c.JSON(http.StatusOK, model.Response{
		Code:    http.StatusOK,
		Message: "success",
		Result:  result,
	})
}

func writeAPIError(c *gin.Context, code int, message string) {
	if code < http.StatusBadRequest {
		code = http.StatusInternalServerError
	}
	c.JSON(code, model.Response{
		Code:    code,
		Message: message,
	})
}

func serveLanguageCatalog(c *gin.Context) {
	catalog, err := singleton.LanguageCatalog()
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "Failed to load language catalog")
		return
	}
	site := singleton.Conf.Language
	if site == "" {
		site = "zh-CN"
	}
	writeAPI(c, gin.H{
		"site":      site,
		"languages": catalog,
	})
}

func serveLanguageFile(c *gin.Context) {
	code := c.Param("code")
	messages, ok, err := singleton.LanguageMessages(code)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "Failed to load language file")
		return
	}
	if !ok {
		writeAPIError(c, http.StatusNotFound, "Language not found")
		return
	}
	writeAPI(c, gin.H{
		"code":     code,
		"messages": messages,
	})
}

type publicAdmin struct {
	ID     uint64 `json:"id"`
	Name   string `json:"name"`
	Avatar string `json:"avatar"`
}

func servePublicBootstrap(c *gin.Context) {
	var admin *publicAdmin
	if u, ok := c.Get(model.CtxKeyAuthorizedUser); ok {
		if user, ok := u.(*model.User); ok && user != nil {
			admin = &publicAdmin{ID: user.ID, Name: user.Name, Avatar: user.AvatarURL}
		}
	}
	writeAPI(c, gin.H{
		"version":               singleton.Version,
		"siteLanguage":          singleton.Conf.Language,
		"brand":                 singleton.Conf.Site.Brand,
		"theme":                 singleton.Conf.Site.Theme,
		"themes":                model.Themes,
		"maxTCPPingValue":       singleton.Conf.MaxTCPPingValue,
		"enableSubscription":    singleton.Conf.EnableSubscription,
		"disableSwitchTemplate": singleton.Conf.DisableSwitchTemplateInFrontend,
		"admin":                 admin,
	})
}

func servePublicLogin(c *gin.Context) {
	loginType := "GitHub"
	registrationLink := "https://github.com/settings/developers"
	switch singleton.Conf.Oauth2.Type {
	case model.ConfigTypeGitee:
		loginType = "Gitee"
		registrationLink = "https://gitee.com/signup"
	case model.ConfigTypeGitlab:
		loginType = "Gitlab"
		registrationLink = "https://gitlab.com/users/sign_up"
	case model.ConfigTypeJihulab:
		loginType = "Jihulab"
		registrationLink = "https://jihulab.com/users/sign_up"
	case model.ConfigTypeGitea:
		loginType = "Gitea"
		registrationLink = singleton.Conf.Oauth2.Endpoint + "/user/sign_up"
	case model.ConfigTypeCloudflare:
		loginType = "Cloudflare"
		registrationLink = "https://dash.cloudflare.com/sign-up/teams"
	case model.ConfigTypeOidc:
		loginType = singleton.Conf.Oauth2.OidcDisplayName
		registrationLink = singleton.Conf.Oauth2.OidcRegisterURL
	}
	writeAPI(c, gin.H{
		"loginType":        loginType,
		"registrationLink": registrationLink,
		"passwordEnabled":  singleton.Conf.PasswordLoginActive(),
		"oauthEnabled":     !singleton.Conf.Oauth2.DisableOauthLogin,
		"twoFactorEnabled": singleton.Conf.TwoFactorActive(),
		"passkeyEnabled":   singleton.PasskeyEnabled(),
		"oidcAutoLogin":    singleton.Conf.Oauth2.OidcAutoLogin && !singleton.Conf.Oauth2.DisableOauthLogin,
	})
}
