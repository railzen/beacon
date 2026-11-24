package controller

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"time"

	"code.cloudfoundry.org/bytefmt"
	"github.com/gin-gonic/gin"
	"github.com/jinzhu/copier"

	"github.com/railzen/beacon/model"
	"github.com/railzen/beacon/pkg/mygin"
	"github.com/railzen/beacon/pkg/utils"
	"github.com/railzen/beacon/service/singleton"
)

func (cp *commonPage) frontServers(c *gin.Context) {
	stat, err := cp.getServerStat(c, true)
	if err != nil {
		c.JSON(http.StatusOK, model.Response{Code: http.StatusInternalServerError, Message: "服务器状态获取失败"})
		return
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", ensureServerStatArray(stat))
}

type serviceDayCell struct {
	ClassName    string  `json:"className"`
	Date         string  `json:"date"`
	Availability string  `json:"availability"`
	Delay        string  `json:"delay"`
	Percent      float32 `json:"percent"`
}

type serviceDisplayRow struct {
	Name           string           `json:"name"`
	TotalUptime    string           `json:"totalUptime"`
	TodayClass     string           `json:"todayClass"`
	TodayPercent   float32          `json:"todayPercent"`
	TodayStatusKey string           `json:"todayStatusKey"`
	Days           []serviceDayCell `json:"days"`
}

type cycleDisplayRow struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Server      string  `json:"server"`
	From        string  `json:"from"`
	To          string  `json:"to"`
	Max         string  `json:"max"`
	Min         string  `json:"min"`
	NextCheck   string  `json:"nextCheck"`
	Usage       string  `json:"usage"`
	LeftText    string  `json:"leftText"`
	LeftPercent float64 `json:"leftPercent"`
	BarClass    string  `json:"barClass"`
}

func (cp *commonPage) frontService(c *gin.Context) {
	services, cycle := cp.servicePayload(c)
	writeAPI(c, gin.H{
		"services": publicServices(services),
		"rows":     serviceDisplayRows(services),
		"cycle":    cycleDisplayRows(cycle),
		"hasCycle": len(cycle) > 0,
	})
}

// publicServiceMonitor 只留下页面会读的名称和类型。目标地址、通知组和触发任务不进公开接口。
type publicServiceMonitor struct {
	Name string `json:"Name"`
	Type uint8  `json:"Type"`
}

type publicServiceItem struct {
	Monitor     publicServiceMonitor `json:"Monitor"`
	CurrentUp   uint64               `json:"CurrentUp"`
	CurrentDown uint64               `json:"CurrentDown"`
	TotalUp     uint64               `json:"TotalUp"`
	TotalDown   uint64               `json:"TotalDown"`
	Delay       *[30]float32         `json:"Delay"`
	Up          *[30]int             `json:"Up"`
	Down        *[30]int             `json:"Down"`
}

func publicServices(services map[uint64]model.ServiceItemResponse) map[uint64]publicServiceItem {
	out := make(map[uint64]publicServiceItem, len(services))
	for id, item := range services {
		view := publicServiceItem{
			CurrentUp:   item.CurrentUp,
			CurrentDown: item.CurrentDown,
			TotalUp:     item.TotalUp,
			TotalDown:   item.TotalDown,
			Delay:       item.Delay,
			Up:          item.Up,
			Down:        item.Down,
		}
		if item.Monitor != nil {
			view.Monitor.Name = item.Monitor.Name
			view.Monitor.Type = item.Monitor.Type
		}
		out[id] = view
	}
	return out
}

// cloneServiceItem 复制当天和 30 天数组。监控循环会改原数组，接口返回期间不能共用。
func cloneServiceItem(item *model.ServiceItemResponse) model.ServiceItemResponse {
	copied := *item
	if item.Delay != nil {
		delay := *item.Delay
		copied.Delay = &delay
	}
	if item.Up != nil {
		up := *item.Up
		copied.Up = &up
	}
	if item.Down != nil {
		down := *item.Down
		copied.Down = &down
	}
	if item.Monitor != nil {
		monitor := *item.Monitor
		copied.Monitor = &monitor
	}
	return copied
}

func (cp *commonPage) servicePayload(c *gin.Context) (map[uint64]model.ServiceItemResponse, map[uint64]model.CycleTransferStats) {
	_, isMember := c.Get(model.CtxKeyAuthorizedUser)
	_, isViewPasswordVerfied := c.Get(model.CtxKeyViewPasswordVerified)
	authorized := isMember || isViewPasswordVerfied

	res, _, _ := cp.requestGroup.Do(fmt.Sprintf("servicePageAPI::%t", authorized), func() (interface{}, error) {
		loaded := singleton.ServiceSentinelShared.LoadStats()
		stats := make(map[uint64]model.ServiceItemResponse, len(loaded))
		for id, item := range loaded {
			if item == nil || item.Monitor == nil || !item.Monitor.EnableShowInService {
				continue
			}
			stats[id] = cloneServiceItem(item)
		}
		var statsStore map[uint64]model.CycleTransferStats
		singleton.AlertsLock.RLock()
		copier.CopyWithOption(&statsStore, singleton.AlertsCycleTransferStatsStore, copier.Option{DeepCopy: true})
		singleton.AlertsLock.RUnlock()
		if !authorized {
			statsStore = filterCycleForGuest(statsStore)
		}
		if stats == nil {
			stats = map[uint64]model.ServiceItemResponse{}
		}
		if statsStore == nil {
			statsStore = map[uint64]model.CycleTransferStats{}
		}
		return []interface{}{stats, statsStore}, nil
	})
	parts := res.([]interface{})
	return parts[0].(map[uint64]model.ServiceItemResponse), parts[1].(map[uint64]model.CycleTransferStats)
}

func filterCycleForGuest(cycleTransferStats map[uint64]model.CycleTransferStats) map[uint64]model.CycleTransferStats {
	filtered := make(map[uint64]model.CycleTransferStats, len(cycleTransferStats))
	singleton.ServerLock.RLock()
	defer singleton.ServerLock.RUnlock()
	for k, v := range cycleTransferStats {
		serverName := make(map[uint64]string, len(v.ServerName))
		transfer := make(map[uint64]uint64, len(v.Transfer))
		nextUpdate := make(map[uint64]time.Time, len(v.NextUpdate))
		for serverID, name := range v.ServerName {
			if s, ok := singleton.ServerList[serverID]; ok && s.HideForGuest {
				continue
			}
			serverName[serverID] = name
			if t, ok2 := v.Transfer[serverID]; ok2 {
				transfer[serverID] = t
			}
			if nu, ok2 := v.NextUpdate[serverID]; ok2 {
				nextUpdate[serverID] = nu
			}
		}
		filtered[k] = model.CycleTransferStats{
			Name:       v.Name,
			From:       v.From,
			To:         v.To,
			Max:        v.Max,
			Min:        v.Min,
			ServerName: serverName,
			Transfer:   transfer,
			NextUpdate: nextUpdate,
		}
	}
	return filtered
}

func serviceDisplayRows(services map[uint64]model.ServiceItemResponse) []serviceDisplayRow {
	ids := make([]uint64, 0, len(services))
	for id := range services {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	rows := make([]serviceDisplayRow, 0, len(ids))
	for _, id := range ids {
		service := services[id]
		name := ""
		if service.Monitor != nil {
			name = service.Monitor.Name
		}
		today := serviceDivU64(service.CurrentUp, service.CurrentUp+service.CurrentDown)
		row := serviceDisplayRow{
			Name:           name,
			TotalUptime:    fmt.Sprintf("%.3f", service.TotalUptime()),
			TodayClass:     serviceClassName(today),
			TodayPercent:   today,
			TodayStatusKey: statusMessageID(today),
			Days:           make([]serviceDayCell, 0, 30),
		}
		var delay [30]float32
		var up, down [30]int
		if service.Delay != nil {
			delay = *service.Delay
		}
		if service.Up != nil {
			up = *service.Up
		}
		if service.Down != nil {
			down = *service.Down
		}
		for i := 0; i < 30; i++ {
			percent := serviceDiv(up[i], up[i]+down[i])
			row.Days = append(row.Days, serviceDayCell{
				ClassName:    serviceClassName(percent),
				Date:         dayBeforeLabel(i),
				Availability: fmt.Sprintf("%.3f", percent),
				Delay:        fmt.Sprintf("%.3f", delay[i]),
				Percent:      percent,
			})
		}
		rows = append(rows, row)
	}
	return rows
}

func serviceClassName(percent float32) string {
	if percent == 0 {
		return ""
	}
	if percent > 95 {
		return "good"
	}
	if percent > 80 {
		return "warning"
	}
	return "danger"
}

func serviceDiv(a, b int) float32 {
	if b == 0 {
		if a > 0 {
			return 100
		}
		return 0
	}
	if a == 0 {
		return 0.00001 / float32(b) * 100
	}
	return float32(a) / float32(b) * 100
}

func serviceDivU64(a, b uint64) float32 {
	if b == 0 {
		if a > 0 {
			return 100
		}
		return 0
	}
	if a == 0 {
		return 0.00001 / float32(b) * 100
	}
	return float32(a) / float32(b) * 100
}

func statusMessageID(percent float32) string {
	switch singleton.GetStatusCode(percent) {
	case singleton.StatusNoData:
		return "StatusNoData"
	case singleton.StatusGood:
		return "StatusGood"
	case singleton.StatusLowAvailability:
		return "StatusLowAvailability"
	case singleton.StatusDown:
		return "StatusDown"
	default:
		return ""
	}
}

func dayBeforeLabel(i int) string {
	year, month, day := time.Now().Date()
	today := time.Date(year, month, day, 0, 0, 0, 0, singleton.Loc)
	return today.AddDate(0, 0, i-29).Format("01/02")
}

func cycleServerIDs(transfer map[uint64]uint64) []uint64 {
	ids := make([]uint64, 0, len(transfer))
	singleton.SortedServerLock.RLock()
	for _, s := range singleton.SortedServerList {
		if _, ok := transfer[s.ID]; ok {
			ids = append(ids, s.ID)
		}
	}
	singleton.SortedServerLock.RUnlock()
	if len(ids) == len(transfer) {
		return ids
	}
	listed := make(map[uint64]struct{}, len(ids))
	for _, id := range ids {
		listed[id] = struct{}{}
	}
	rest := make([]uint64, 0, len(transfer)-len(ids))
	for id := range transfer {
		if _, ok := listed[id]; !ok {
			rest = append(rest, id)
		}
	}
	sort.Slice(rest, func(i, j int) bool { return rest[i] < rest[j] })
	return append(ids, rest...)
}

func cycleDisplayRows(stats map[uint64]model.CycleTransferStats) []cycleDisplayRow {
	ids := make([]uint64, 0, len(stats))
	for id := range stats {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	rows := make([]cycleDisplayRow, 0)
	for _, id := range ids {
		item := stats[id]
		for _, serverID := range cycleServerIDs(item.Transfer) {
			transfer := item.Transfer[serverID]
			percent := transLeftPercent(uintToFloat(transfer), uintToFloat(item.Max))
			next := item.NextUpdate[serverID]
			rows = append(rows, cycleDisplayRow{
				ID:          strconv.FormatUint(id, 10),
				Name:        item.Name,
				Server:      item.ServerName[serverID],
				From:        item.From.In(singleton.Loc).Format("01/02/2006 15:04:05"),
				To:          item.To.In(singleton.Loc).Format("01/02/2006 15:04:05"),
				Max:         bytefmt.ByteSize(item.Max),
				Min:         bytefmt.ByteSize(item.Min),
				NextCheck:   time.Until(next).Round(time.Second).String(),
				Usage:       bytefmt.ByteSize(transfer),
				LeftText:    transLeft(item.Max, transfer),
				LeftPercent: percent,
				BarClass:    transClassName(percent),
			})
		}
	}
	return rows
}

func uintToFloat(value uint64) float64 {
	parsed, _ := strconv.ParseFloat(strconv.FormatUint(value, 10), 64)
	return parsed
}

func transLeftPercent(used, max float64) float64 {
	if max == 0 {
		return 0
	}
	n, _ := strconv.ParseFloat(fmt.Sprintf("%.2f", 100-(used/max)*100), 64)
	if n < 0 {
		n = 0
	}
	return n
}

func transLeft(max, used uint64) string {
	if used > max {
		return "0B"
	}
	return bytefmt.ByteSize(max - used)
}

func transClassName(percent float64) string {
	if percent == 0 {
		return "offline"
	}
	if percent > 50 {
		return "fine"
	}
	if percent > 20 {
		return "warning"
	}
	if percent > 0 {
		return "error"
	}
	return "offline"
}

type networkPayload struct {
	Now          int64           `json:"now"`
	Servers      []*model.Server `json:"servers"`
	MonitorInfos interface{}     `json:"monitorInfos"`
	ServerID     uint64          `json:"serverId"`
}

func (cp *commonPage) frontNetwork(c *gin.Context) {
	payload, errInfo := cp.prepareNetwork(c)
	if errInfo != nil {
		c.JSON(http.StatusOK, model.Response{Code: errInfo.Code, Message: errInfo.Msg})
		return
	}
	writeAPI(c, payload)
}

func (cp *commonPage) prepareNetwork(c *gin.Context) (*networkPayload, *mygin.ErrInfo) {
	var (
		monitorHistory *model.MonitorHistory
		servers        []*model.Server
		id             uint64
	)
	_, isMember := c.Get(model.CtxKeyAuthorizedUser)
	_, isViewPasswordVerfied := c.Get(model.CtxKeyViewPasswordVerified)
	authorized := isMember || isViewPasswordVerfied

	fail := func(code int, msg string) (*networkPayload, *mygin.ErrInfo) {
		return nil, &mygin.ErrInfo{
			Code:  code,
			Title: "请求失败",
			Msg:   "请求参数有误：" + msg,
			Link:  "/",
			Btn:   "返回重试",
		}
	}

	pickDefaultServerID := func() uint64 {
		singleton.SortedServerLock.RLock()
		defer singleton.SortedServerLock.RUnlock()
		if authorized && len(singleton.SortedServerList) > 0 {
			return singleton.SortedServerList[0].ID
		}
		if len(singleton.SortedServerListForGuest) > 0 {
			return singleton.SortedServerListForGuest[0].ID
		}
		return 0
	}

	id = pickDefaultServerID()
	if err := singleton.DB.Model(&model.MonitorHistory{}).Select("monitor_id, server_id").
		Where("monitor_id != 0 and server_id != 0").Limit(1).First(&monitorHistory).Error; err != nil {
		return fail(http.StatusForbidden, "server monitor history not found")
	} else if monitorHistory != nil && monitorHistory.ServerID != 0 {
		singleton.ServerLock.RLock()
		server := singleton.ServerList[monitorHistory.ServerID]
		singleton.ServerLock.RUnlock()
		if server != nil && (!server.HideForGuest || authorized) {
			id = monitorHistory.ServerID
		}
	}

	idStr := c.Param("id")
	if idStr != "" {
		parsed, err := strconv.ParseUint(idStr, 10, 64)
		if err != nil {
			return fail(http.StatusForbidden, err.Error())
		}
		id = parsed
		singleton.ServerLock.RLock()
		server, ok := singleton.ServerList[id]
		singleton.ServerLock.RUnlock()
		if !ok {
			return fail(http.StatusForbidden, "server id not found")
		}
		if server.HideForGuest && !authorized {
			return fail(http.StatusNotFound, "server id not found")
		}
	} else {
		singleton.ServerLock.RLock()
		server := singleton.ServerList[id]
		singleton.ServerLock.RUnlock()
		if server != nil && server.HideForGuest && !authorized {
			id = pickDefaultServerID()
		}
	}
	if id == 0 {
		return fail(http.StatusForbidden, "no visible server")
	}

	serverIDs, err := serverIDsWithMonitorHistory()
	if err != nil {
		return fail(http.StatusForbidden, "no server with monitor histories")
	}
	singleton.SortedServerLock.RLock()
	serverList := singleton.SortedServerList
	if !authorized {
		serverList = singleton.SortedServerListForGuest
	}
	for _, server := range serverList {
		for _, sid := range serverIDs {
			if server.ID == sid {
				servers = append(servers, server)
			}
		}
	}
	singleton.SortedServerLock.RUnlock()
	if servers == nil {
		servers = []*model.Server{}
	}
	for i, server := range servers {
		servers[i] = snapshotPublicServer(server)
	}
	histories := singleton.MonitorAPI.GetMonitorHistories(map[string]any{"server_id": id})
	return &networkPayload{
		Now:          time.Now().Unix() * 1000,
		Servers:      servers,
		MonitorInfos: histories,
		ServerID:     id,
	}, nil
}

// snapshotPublicServer 复制主机和状态。探针会改原对象，网络页返回期间不能共用。
func snapshotPublicServer(server *model.Server) *model.Server {
	if server == nil {
		return nil
	}
	item := *server
	host, state, lastActive, prevIn, prevOut := server.RuntimeSnapshot()
	item.Host = host
	item.State = state
	item.LastActive = lastActive
	item.PrevTransferInSnapshot = prevIn
	item.PrevTransferOutSnapshot = prevOut
	return &item
}

// ensureServerStatArray 让空列表序列化成 [] 而不是被 omitempty 吃掉。
func ensureServerStatArray(raw []byte) []byte {
	var payload map[string]interface{}
	if err := utils.Json.Unmarshal(raw, &payload); err != nil || payload["servers"] != nil {
		return raw
	}
	payload["servers"] = []interface{}{}
	encoded, err := utils.Json.Marshal(payload)
	if err != nil {
		return raw
	}
	return encoded
}
