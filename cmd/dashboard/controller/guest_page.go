package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/railzen/beacon/pkg/mygin"
	"github.com/railzen/beacon/service/singleton"
)

type guestPage struct {
	r *gin.Engine
}

func (gp *guestPage) serve() {
	gr := gp.r.Group("")
	gr.Use(mygin.Authorize(mygin.AuthorizeOption{
		GuestOnly: true,
		IsPage:    true,
		Msg:       "您已登录",
		Btn:       "返回首页",
		Redirect:  "/",
	}))
	gr.GET("/login", gp.login)

	oauth := &oauth2controller{
		r: gr,
	}
	oauth.serve()
}

func (gp *guestPage) login(c *gin.Context) {
	if !singleton.Conf.LoginAvailable() {
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusForbidden,
			Title: "登录失败",
			Msg:   "当前未启用任何登录方式，请联系管理员",
		}, true)
		return
	}
	if singleton.Conf.Oauth2.OidcAutoLogin && !singleton.Conf.Oauth2.DisableOauthLogin {
		c.Redirect(http.StatusFound, "/oauth2/login")
		return
	}
	c.HTML(http.StatusOK, "dashboard-"+singleton.Conf.Site.DashboardTheme+"/login", mygin.CommonEnvironment(c, gin.H{
		"TitleID": "Login",
	}))
}
