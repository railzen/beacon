package controller

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/hashicorp/go-uuid"
	"golang.org/x/sync/singleflight"

	"github.com/railzen/beacon/model"
	"github.com/railzen/beacon/pkg/audit"
	"github.com/railzen/beacon/pkg/mygin"
	"github.com/railzen/beacon/pkg/utils"
	"github.com/railzen/beacon/pkg/websocketx"
	"github.com/railzen/beacon/proto"
	"github.com/railzen/beacon/resource"
	"github.com/railzen/beacon/service/rpc"
	"github.com/railzen/beacon/service/singleton"
)

type commonPage struct {
	r            *gin.Engine
	requestGroup singleflight.Group
}

func (cp *commonPage) serve() {
	public := cp.r.Group("")
	public.Use(mygin.Authorize(mygin.AuthorizeOption{}))
	admin := cp.r.Group("/api/admin")
	admin.Use(mygin.Authorize(mygin.AuthorizeOption{
		MemberOnly: true,
		IsPage:     false,
		AllowAPI:   false,
		Msg:        "Authentication required",
		Btn:        "Login",
		Redirect:   "/login",
	}))
	admin.Use(mygin.RequireSuperAdmin())
	registerPublicAndAdminAPI(public, admin)

	cr := cp.r.Group("")
	cr.Use(mygin.Authorize(mygin.AuthorizeOption{}))
	cr.Use(mygin.PreferredTheme)
	cr.POST("/view-password", cp.issueViewPassword)
	cr.GET("/terminal/:id", cp.terminal)
	front := cr.Group("/api/front")
	front.Use(mygin.ValidateViewPassword(mygin.ValidateViewPasswordOption{
		IsPage:        false,
		AbortWhenFail: true,
	}))
	front.GET("/service", cp.frontService)
	front.GET("/network", cp.frontNetwork)
	front.GET("/network/:id", cp.frontNetwork)
	cr.Use(mygin.ValidateViewPassword(mygin.ValidateViewPasswordOption{
		IsPage:        true,
		AbortWhenFail: true,
	}))
	cr.GET("/", cp.home)
	cr.GET("/subscriptions", cp.subscriptions)
	cr.GET("/service", cp.service)
	// TODO: 界面直接跳转使用该接口
	cr.GET("/network/:id", cp.network)
	cr.GET("/network", cp.network)
	cr.GET("/ws", cp.ws)
	cr.POST("/terminal", cp.createTerminal)
	cr.POST("/file", cp.createFM)
	cr.GET("/file/:id", cp.fm)
}

type viewPasswordForm struct {
	Password string
}

func (p *commonPage) issueViewPassword(c *gin.Context) {
	if !allowAuthRateLimitedCheck(c) {
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusTooManyRequests,
			Title: "Too Many Requests",
			Msg:   "Too many requests, please try again later",
		}, true)
		c.Abort()
		return
	}

	var vpf viewPasswordForm
	err := c.ShouldBind(&vpf)
	var hash string
	statusCode := http.StatusBadRequest
	title := "Bad Request"
	failMsg := ""
	if err == nil && vpf.Password != singleton.Conf.Site.ViewPassword {
		err = errors.New("wrong view password")
		statusCode = http.StatusUnauthorized
		title = "Unauthorized"
		failMsg = "Wrong access password"
	}
	if err == nil {
		hash = mygin.HashViewPassword(vpf.Password)
	}
	if err != nil {
		if failMsg == "" {
			failMsg = err.Error()
		}
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  statusCode,
			Title: title,
			Msg:   failMsg,
		}, true)
		c.Abort()
		return
	}
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(singleton.Conf.Site.CookieName+"-vp", hash, 60*60*24, "/", "", mygin.CookieSecure(c), true)
	c.Redirect(http.StatusFound, mygin.SafeRedirectPath(c))
}

func (p *commonPage) subscriptions(c *gin.Context) {
	if _, authorized := c.Get(model.CtxKeyAuthorizedUser); !authorized {
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusUnauthorized,
			Title: "Unauthorized",
			Msg:   "Authentication required",
			Link:  "/login",
			Btn:   "Login",
		}, true)
		return
	}
	if mygin.BlockIfNotSuperAdmin(c, true) {
		return
	}
	if !singleton.Conf.EnableSubscription {
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusNotFound,
			Title: "Not Found",
			Msg:   "Subscription management is not enabled",
			Link:  "/",
			Btn:   "Back to Home",
		}, true)
		return
	}
	themeTemplate := mygin.GetPreferredTheme(c, "/subscription")
	if !resource.IsTemplateFileExist("template/"+themeTemplate+".html") && !utils.IsFileExists("resource/template/"+themeTemplate+".html") {
		c.Redirect(http.StatusFound, "/subscription")
		return
	}
	c.HTML(http.StatusOK, themeTemplate, mygin.CommonEnvironment(c, gin.H{
		"TitleID": "Subscription",
	}))
}

func (p *commonPage) service(c *gin.Context) {
	c.HTML(http.StatusOK, mygin.GetPreferredTheme(c, "/service"), mygin.CommonEnvironment(c, gin.H{
		"TitleID": "ServicesStatus",
	}))
}

func serverIDsWithMonitorHistory() ([]uint64, error) {
	var ids []uint64
	err := singleton.DB.Raw(`
		SELECT s.id
		FROM servers AS s
		WHERE s.deleted_at IS NULL
		  AND EXISTS (
			  SELECT 1
			  FROM monitor_histories AS mh
			  WHERE mh.deleted_at IS NULL
			    AND mh.server_id = s.id
			  LIMIT 1
		  )
	`).Scan(&ids).Error
	return ids, err
}

func (cp *commonPage) network(c *gin.Context) {
	if _, errInfo := cp.prepareNetwork(c); errInfo != nil {
		mygin.ShowErrorPage(c, *errInfo, true)
		return
	}
	c.HTML(http.StatusOK, mygin.GetPreferredTheme(c, "/network"), mygin.CommonEnvironment(c, gin.H{}))
}

func serverStatFlightKey(authorized, withPublicNote bool) string {
	return fmt.Sprintf("serverStats::%t::%t", authorized, withPublicNote)
}

func (cp *commonPage) getServerStat(c *gin.Context, withPublicNote bool) ([]byte, error) {
	_, isMember := c.Get(model.CtxKeyAuthorizedUser)
	_, isViewPasswordVerfied := c.Get(model.CtxKeyViewPasswordVerified)
	authorized := isMember || isViewPasswordVerfied
	// 实时通道第一条要公开备注，后面的不要。两种请求会同时打进来，不能共用同一次结果。
	v, err, _ := cp.requestGroup.Do(serverStatFlightKey(authorized, withPublicNote), func() (interface{}, error) {
		singleton.SortedServerLock.RLock()
		defer singleton.SortedServerLock.RUnlock()

		var serverList []*model.Server
		if authorized {
			serverList = singleton.SortedServerList
		} else {
			serverList = singleton.SortedServerListForGuest
		}

		var servers []*model.Server
		for _, server := range serverList {
			item := snapshotPublicServer(server)
			if item == nil {
				continue
			}
			if !withPublicNote {
				item.PublicNote = ""
			}
			servers = append(servers, item)
		}
		if servers == nil {
			servers = []*model.Server{}
		}

		return utils.Json.Marshal(Data{
			Now:     time.Now().Unix() * 1000,
			Servers: servers,
		})
	})
	if err != nil || v == nil {
		if err == nil {
			err = errors.New("server status is empty")
		}
		return nil, err
	}
	stat, ok := v.([]byte)
	if !ok {
		return nil, errors.New("invalid server status format")
	}
	return stat, nil
}

func (cp *commonPage) home(c *gin.Context) {
	if _, err := cp.getServerStat(c, true); err != nil {
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusInternalServerError,
			Title: "System Error",
			Msg:   "Failed to get server status",
			Link:  "/",
			Btn:   "Back to Home",
		}, true)
		return
	}
	c.HTML(http.StatusOK, mygin.GetPreferredTheme(c, "/home"), mygin.CommonEnvironment(c, gin.H{}))
}

var upgrader = websocket.Upgrader{
	ReadBufferSize:  32768,
	WriteBufferSize: 32768,
	CheckOrigin: func(r *http.Request) bool {
		origin := r.Header.Get("Origin")
		if origin == "" {
			return true
		}
		u, err := url.Parse(origin)
		if err != nil {
			return false
		}
		return u.Host == r.Host
	},
}

type Data struct {
	Now     int64           `json:"now,omitempty"`
	Servers []*model.Server `json:"servers"`
}

func (cp *commonPage) ws(c *gin.Context) {
	release, ok := acquireWebSocketSlot(c, webSocketPublicSlots, "public websocket")
	if !ok {
		return
	}
	defer release()

	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusInternalServerError,
			Title: "Network Error",
			Msg:   "WebSocket upgrade failed",
			Link:  "/",
			Btn:   "Back to Home",
		}, true)
		return
	}
	defer conn.Close()
	count := 0
	for {
		// 首页首屏数据就取第一条消息，所以第一条带公开备注，后面的不带。
		stat, err := cp.getServerStat(c, count == 0)
		if err != nil {
			time.Sleep(time.Second * 2)
			continue
		}
		_ = conn.SetWriteDeadline(time.Now().Add(publicWebSocketWriteTimeout))
		if err := conn.WriteMessage(websocket.TextMessage, stat); err != nil {
			break
		}
		count += 1
		if count%4 == 0 {
			_ = conn.SetWriteDeadline(time.Now().Add(publicWebSocketWriteTimeout))
			err = conn.WriteMessage(websocket.PingMessage, []byte{})
			if err != nil {
				break
			}
		}
		time.Sleep(time.Second * 2)
	}
}

func (cp *commonPage) terminal(c *gin.Context) {
	if _, authorized := c.Get(model.CtxKeyAuthorizedUser); !authorized {
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusUnauthorized,
			Title: "Unauthorized",
			Msg:   "Authentication required",
			Link:  "/login",
			Btn:   "Login",
		}, true)
		return
	}
	if mygin.BlockIfNotSuperAdmin(c, true) {
		return
	}
	streamId := c.Param("id")
	if _, err := rpc.BeaconHandlerSingleton.GetStream(streamId); err != nil {
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusNotFound,
			Title: "Not Found",
			Msg:   "Terminal session not found",
			Link:  "/",
			Btn:   "Back to Home",
		}, true)
		return
	}
	release, ok := acquireWebSocketSlot(c, webSocketAdminSlots, "admin websocket")
	if !ok {
		rpc.BeaconHandlerSingleton.CloseStream(streamId)
		return
	}
	defer release()
	defer rpc.BeaconHandlerSingleton.CloseStream(streamId)

	wsConn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusInternalServerError,
			Title: "Network Error",
			Msg:   "WebSocket upgrade failed",
			Link:  "/",
			Btn:   "Back to Home",
		}, true)
		return
	}
	defer wsConn.Close()
	conn := websocketx.NewConn(wsConn)

	go func() {
		// PING 保活
		for {
			if err := conn.WriteMessage(websocket.PingMessage, []byte{}); err != nil {
				return
			}
			time.Sleep(time.Second * 10)
		}
	}()

	if err = rpc.BeaconHandlerSingleton.UserConnected(streamId, conn); err != nil {
		return
	}

	rpc.BeaconHandlerSingleton.StartTerminalStream(streamId, time.Second*10)
}

// showTwoFactorGrantPage 页面类敏感操作未授权时渲染验证页，验证通过后以原参数重新提交到 action。
func showTwoFactorGrantPage(c *gin.Context, action string, fields map[string]string) {
	c.HTML(http.StatusOK, "dashboard-"+singleton.Conf.Site.DashboardTheme+"/error", mygin.CommonEnvironment(c, gin.H{
		"TitleID":              "TwoFactorGrantTitle",
		"TwoFactorGrantAction": action,
		"TwoFactorGrantFields": fields,
	}))
}

type createTerminalRequest struct {
	Host     string
	Protocol string
	ID       uint64
}

func (cp *commonPage) createTerminal(c *gin.Context) {
	if _, authorized := c.Get(model.CtxKeyAuthorizedUser); !authorized {
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusUnauthorized,
			Title: "Unauthorized",
			Msg:   "Authentication required",
			Link:  "/login",
			Btn:   "Login",
		}, true)
		return
	}
	if mygin.BlockIfNotSuperAdmin(c, true) {
		return
	}
	if !mygin.TwoFactorGranted(c) {
		showTwoFactorGrantPage(c, "/terminal", map[string]string{
			"Host":     c.PostForm("Host"),
			"Protocol": c.PostForm("Protocol"),
			"ID":       c.PostForm("ID"),
		})
		return
	}
	var createTerminalReq createTerminalRequest
	if err := c.ShouldBind(&createTerminalReq); err != nil {
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusBadRequest,
			Title: "Bad Request",
			Msg:   "Invalid request parameters: " + err.Error(),
			Link:  "/server",
			Btn:   "Retry",
		}, true)
		return
	}

	streamId, err := uuid.GenerateUUID()
	if err != nil {
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusInternalServerError,
			Title: "System Error",
			Msg:   "Failed to generate session ID",
			Link:  "/server",
			Btn:   "Retry",
		}, true)
		return
	}

	if err := rpc.BeaconHandlerSingleton.CreateStream(streamId); err != nil {
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusServiceUnavailable,
			Title: "Service Unavailable",
			Msg:   err.Error(),
			Link:  "/server",
			Btn:   "Retry",
		}, true)
		return
	}

	singleton.ServerLock.RLock()
	server := singleton.ServerList[createTerminalReq.ID]
	singleton.ServerLock.RUnlock()
	if server == nil || server.TaskStream == nil {
		rpc.BeaconHandlerSingleton.CloseStream(streamId)
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusServiceUnavailable,
			Title: "Service Unavailable",
			Msg:   "Server not found or offline",
			Link:  "/server",
			Btn:   "Retry",
		}, true)
		return
	}

	terminalData, _ := utils.Json.Marshal(&model.TerminalTask{
		StreamID: streamId,
	})
	if err := server.SendTask(&proto.Task{
		Type: model.TaskTypeTerminalGRPC,
		Data: string(terminalData),
	}); err != nil {
		rpc.BeaconHandlerSingleton.CloseStream(streamId)
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusBadGateway,
			Title: "Bad Gateway",
			Msg:   "Failed to send task to agent",
			Link:  "/server",
			Btn:   "Retry",
		}, true)
		return
	}

	audit.Record(c, audit.TypeSecurity, "Terminal opened",
		fmt.Sprintf("server: %s (ID %d)", server.Name, server.ID))

	c.HTML(http.StatusOK, "dashboard-"+singleton.Conf.Site.DashboardTheme+"/terminal", mygin.CommonEnvironment(c, gin.H{
		"SessionID":  streamId,
		"ServerName": server.Name,
		"ServerID":   server.ID,
	}))
}

func (cp *commonPage) fm(c *gin.Context) {
	if _, authorized := c.Get(model.CtxKeyAuthorizedUser); !authorized {
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusUnauthorized,
			Title: "Unauthorized",
			Msg:   "Authentication required",
			Link:  "/login",
			Btn:   "Login",
		}, true)
		return
	}
	if mygin.BlockIfNotSuperAdmin(c, true) {
		return
	}
	streamId := c.Param("id")
	if _, err := rpc.BeaconHandlerSingleton.GetStream(streamId); err != nil {
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusNotFound,
			Title: "Not Found",
			Msg:   "File manager session not found",
			Link:  "/",
			Btn:   "Back to Home",
		}, true)
		return
	}
	release, ok := acquireWebSocketSlot(c, webSocketAdminSlots, "admin websocket")
	if !ok {
		rpc.BeaconHandlerSingleton.CloseStream(streamId)
		return
	}
	defer release()
	defer rpc.BeaconHandlerSingleton.CloseStream(streamId)

	wsConn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusInternalServerError,
			Title: "Network Error",
			Msg:   "WebSocket upgrade failed",
			Link:  "/",
			Btn:   "Back to Home",
		}, true)
		return
	}
	defer wsConn.Close()
	conn := websocketx.NewConn(wsConn)

	go func() {
		// PING 保活
		for {
			if err := conn.WriteMessage(websocket.PingMessage, []byte{}); err != nil {
				return
			}
			time.Sleep(time.Second * 10)
		}
	}()

	if err = rpc.BeaconHandlerSingleton.UserConnected(streamId, conn); err != nil {
		return
	}

	rpc.BeaconHandlerSingleton.StartStream(streamId, time.Second*10)
}

func (cp *commonPage) createFM(c *gin.Context) {
	if _, authorized := c.Get(model.CtxKeyAuthorizedUser); !authorized {
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusUnauthorized,
			Title: "Unauthorized",
			Msg:   "Authentication required",
			Link:  "/login",
			Btn:   "Login",
		}, true)
		return
	}
	if mygin.BlockIfNotSuperAdmin(c, true) {
		return
	}
	if !mygin.TwoFactorGranted(c) {
		showTwoFactorGrantPage(c, "/file", map[string]string{"id": c.PostForm("id")})
		return
	}
	IdString := c.PostForm("id")
	streamId, err := uuid.GenerateUUID()
	if err != nil {
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusInternalServerError,
			Title: "System Error",
			Msg:   "Failed to generate session ID",
			Link:  "/server",
			Btn:   "Retry",
		}, true)
		return
	}

	if err := rpc.BeaconHandlerSingleton.CreateStream(streamId); err != nil {
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusServiceUnavailable,
			Title: "Service Unavailable",
			Msg:   err.Error(),
			Link:  "/server",
			Btn:   "Retry",
		}, true)
		return
	}

	serverId, err := strconv.Atoi(IdString)
	if err != nil {
		rpc.BeaconHandlerSingleton.CloseStream(streamId)
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusBadRequest,
			Title: "Bad Request",
			Msg:   "Invalid request parameters: " + err.Error(),
			Link:  "/server",
			Btn:   "Retry",
		}, true)
		return
	}

	singleton.ServerLock.RLock()
	server := singleton.ServerList[uint64(serverId)]
	singleton.ServerLock.RUnlock()
	if server == nil || server.TaskStream == nil {
		rpc.BeaconHandlerSingleton.CloseStream(streamId)
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusServiceUnavailable,
			Title: "Service Unavailable",
			Msg:   "Server not found or offline",
			Link:  "/server",
			Btn:   "Retry",
		}, true)
		return
	}

	fmData, _ := utils.Json.Marshal(&model.TaskFM{
		StreamID: streamId,
	})
	if err := server.SendTask(&proto.Task{
		Type: model.TaskTypeFM,
		Data: string(fmData),
	}); err != nil {
		rpc.BeaconHandlerSingleton.CloseStream(streamId)
		mygin.ShowErrorPage(c, mygin.ErrInfo{
			Code:  http.StatusBadGateway,
			Title: "Bad Gateway",
			Msg:   "Failed to send task to agent",
			Link:  "/server",
			Btn:   "Retry",
		}, true)
		return
	}

	c.HTML(http.StatusOK, "dashboard-"+singleton.Conf.Site.DashboardTheme+"/file", mygin.CommonEnvironment(c, gin.H{
		"SessionID": streamId,
	}))
}
