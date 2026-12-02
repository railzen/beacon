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
		Msg:       "Already logged in",
		Btn:       "Back to Home",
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
			Title: "Login Failed",
			Msg:   "No login method is enabled, please contact the administrator",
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
