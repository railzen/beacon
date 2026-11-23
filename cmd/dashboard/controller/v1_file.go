package controller

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/hashicorp/go-uuid"
	"github.com/railzen/beacon/model"
	"github.com/railzen/beacon/pkg/mygin"
	"github.com/railzen/beacon/pkg/utils"
	"github.com/railzen/beacon/pkg/websocketx"
	"github.com/railzen/beacon/proto"
	"github.com/railzen/beacon/service/rpc"
	"github.com/railzen/beacon/service/singleton"
)

func (cv *compatV1) createFM(c *gin.Context) {
	if mygin.BlockIfNotSuperAdmin(c, false) {
		return
	}
	IdString := c.Query("id")

	streamId, err := uuid.GenerateUUID()
	if err != nil {
		c.JSON(500, V1Response[any]{
			Success: false,
			Error:   err.Error(),
		})
		return
	}

	if err := rpc.BeaconHandlerSingleton.CreateStream(streamId); err != nil {
		c.JSON(http.StatusServiceUnavailable, V1Response[any]{
			Success: false,
			Error:   err.Error(),
		})
		return
	}

	serverId, err := strconv.Atoi(IdString)
	if err != nil {
		rpc.BeaconHandlerSingleton.CloseStream(streamId)
		c.JSON(400, V1Response[any]{
			Success: false,
			Error:   err.Error(),
		})
		return
	}

	singleton.ServerLock.RLock()
	server := singleton.ServerList[uint64(serverId)]
	singleton.ServerLock.RUnlock()
	if server == nil || server.TaskStream == nil {
		rpc.BeaconHandlerSingleton.CloseStream(streamId)
		c.JSON(500, V1Response[any]{
			Success: false,
			Error:   "服务器不存在或处于离线状态",
		})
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
		c.JSON(500, V1Response[any]{
			Success: false,
			Error:   err.Error(),
		})
		return
	}

	response := model.V1CreateFMResponse{
		SessionID: streamId,
	}
	c.JSON(200, V1Response[model.V1CreateFMResponse]{
		Success: true,
		Data:    response,
	})
}

func (cv *compatV1) fmStream(c *gin.Context) {
	if mygin.BlockIfNotSuperAdmin(c, false) {
		return
	}
	streamId := c.Param("id")
	if _, err := rpc.BeaconHandlerSingleton.GetStream(streamId); err != nil {
		c.JSON(404, V1Response[any]{
			Success: false,
			Error:   err.Error(),
		})
		return
	}
	defer rpc.BeaconHandlerSingleton.CloseStream(streamId)

	wsConn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		c.JSON(400, V1Response[any]{
			Success: false,
			Error:   err.Error(),
		})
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
