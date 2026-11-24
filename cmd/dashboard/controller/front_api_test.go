package controller

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/railzen/beacon/model"
	"github.com/railzen/beacon/pkg/utils"
)

func TestNetworkServerSnapshotDoesNotShareHost(t *testing.T) {
	host := model.Host{CountryCode: "jp", CPU: []string{"a"}}
	state := model.HostState{CPU: 1}
	server := &model.Server{Name: "n", Host: &host, State: &state}
	copied := snapshotPublicServer(server)
	host.CountryCode = "us"
	host.CPU[0] = "b"
	state.CPU = 9
	if copied.Name != "n" || copied.Host == nil || copied.Host.CountryCode != "jp" || copied.Host.CPU[0] != "a" {
		t.Fatalf("network snapshot shares the live host: %+v", copied.Host)
	}
	if copied.State == nil || copied.State.CPU != 1 {
		t.Fatalf("network snapshot shares the live state: %+v", copied.State)
	}
	server.PublicNote = "bill"
	noteCopy := snapshotPublicServer(server)
	noteCopy.PublicNote = ""
	if server.PublicNote != "bill" {
		t.Fatal("clearing the snapshot note cleared the live server")
	}
}

func TestNetworkPayloadKeepsChartFields(t *testing.T) {
	payload := networkPayload{
		Now:     1700000000000,
		Servers: []*model.Server{{Name: "edge", Secret: "hidden-secret"}},
		MonitorInfos: map[string]any{
			"code":    0,
			"message": "success",
			"result": []map[string]any{{
				"monitor_name": "web",
				"server_name":  "edge",
				"created_at":   []int64{1},
				"avg_delay":    []float32{2},
			}},
		},
		ServerID: 4,
	}
	body, err := json.Marshal(model.Response{Code: 200, Message: "success", Result: payload})
	if err != nil {
		t.Fatal(err)
	}
	var wrapped map[string]any
	if err := json.Unmarshal(body, &wrapped); err != nil {
		t.Fatal(err)
	}
	if wrapped["code"] != float64(200) {
		t.Fatalf("outer code = %v", wrapped["code"])
	}
	result, _ := wrapped["result"].(map[string]any)
	servers, _ := result["servers"].([]any)
	if len(servers) != 1 {
		t.Fatalf("servers = %#v", result["servers"])
	}
	server, _ := servers[0].(map[string]any)
	if server["Name"] != "edge" {
		t.Fatalf("server name = %v", server["Name"])
	}
	if _, ok := server["Secret"]; ok {
		t.Fatal("network payload includes the agent secret")
	}
	infos, _ := result["monitorInfos"].(map[string]any)
	rows, _ := infos["result"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["monitor_name"] != "web" {
		t.Fatalf("monitorInfos.result = %#v", infos["result"])
	}
	if infos["code"] != float64(0) {
		t.Fatalf("monitor history code = %v", infos["code"])
	}

	emptyBody, err := json.Marshal(networkPayload{Servers: []*model.Server{}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(emptyBody), `"servers":[]`) {
		t.Fatalf("empty network server list = %s", emptyBody)
	}
}

func TestPublicServiceHidesMonitorTarget(t *testing.T) {
	delay := [30]float32{1}
	up := [30]int{2}
	down := [30]int{3}
	services := map[uint64]model.ServiceItemResponse{
		7: {
			Monitor:   &model.Monitor{Name: "web", Type: 1, Target: "https://secret.internal/health"},
			CurrentUp: 4,
			Delay:     &delay,
			Up:        &up,
			Down:      &down,
		},
	}
	raw, err := utils.Json.Marshal(publicServices(services))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, "secret.internal") || strings.Contains(text, "Target") {
		t.Fatalf("public service payload includes the monitor target: %s", text)
	}
	var got map[string]struct {
		Monitor struct {
			Name string
			Type uint8
		}
		CurrentUp uint64
	}
	if err := utils.Json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	item := got["7"]
	if item.Monitor.Name != "web" || item.Monitor.Type != 1 || item.CurrentUp != 4 {
		t.Fatalf("public service payload dropped the fields the page reads: %+v", item)
	}
}

func TestCloneServiceItemDoesNotShareHistory(t *testing.T) {
	delay := [30]float32{1}
	up := [30]int{2}
	down := [30]int{3}
	monitor := model.Monitor{Name: "web"}
	item := model.ServiceItemResponse{
		Monitor:   &monitor,
		Delay:     &delay,
		Up:        &up,
		Down:      &down,
		CurrentUp: 4,
	}
	cloned := cloneServiceItem(&item)
	delay[0] = 9
	up[0] = 9
	down[0] = 9
	monitor.Name = "changed"
	if cloned.Delay[0] != 1 || cloned.Up[0] != 2 || cloned.Down[0] != 3 || cloned.Monitor.Name != "web" || cloned.CurrentUp != 4 {
		t.Fatalf("clone shares live service state: %+v name=%s", cloned, cloned.Monitor.Name)
	}
}

func TestServerStatFlightKeySeparatesPublicNote(t *testing.T) {
	if serverStatFlightKey(true, true) == serverStatFlightKey(true, false) {
		t.Fatal("homepage stats and the realtime channel must not share one result")
	}
	if serverStatFlightKey(false, true) == serverStatFlightKey(false, false) {
		t.Fatal("guest homepage stats and the realtime channel must not share one result")
	}
	if serverStatFlightKey(true, true) == serverStatFlightKey(false, true) {
		t.Fatal("member and guest stats must not share one result")
	}
}

func TestCycleHelpersMatchTemplateFuncs(t *testing.T) {
	templateTransLeft := funcMap["TransLeft"].(func(uint64, uint64) string)
	templateTransLeftPercent := funcMap["TransLeftPercent"].(func(float64, float64) float64)
	templateTransClass := funcMap["TransClassName"].(func(float64) string)
	templateUintToFloat := funcMap["UintToFloat"].(func(uint64) float64)
	templateClassName := funcMap["className"].(func(float32) string)
	templateDiv := funcMap["div"].(func(int, int) float32)
	templateDivU64 := funcMap["divU64"].(func(uint64, uint64) float32)

	pairs := [][2]uint64{{0, 0}, {0, 50}, {100, 0}, {100, 100}, {100, 101}, {1 << 53, (1 << 53) + 3}}
	for _, pair := range pairs {
		max, used := pair[0], pair[1]
		if got, want := transLeft(max, used), templateTransLeft(max, used); got != want {
			t.Fatalf("transLeft(%d,%d) = %q, template %q", max, used, got, want)
		}
		gotFloat := uintToFloat(used)
		wantFloat := templateUintToFloat(used)
		if gotFloat != wantFloat {
			t.Fatalf("uintToFloat(%d) = %v, template %v", used, gotFloat, wantFloat)
		}
		gotPercent := transLeftPercent(gotFloat, uintToFloat(max))
		wantPercent := templateTransLeftPercent(wantFloat, templateUintToFloat(max))
		// 用量和上限都是 0 时，模板算出 NaN。JSON 不能编码 NaN，接口改为 0，进度条样式仍是离线。
		if max == 0 && used == 0 {
			if gotPercent != 0 {
				t.Fatalf("transLeftPercent(0,0) = %v, want 0", gotPercent)
			}
		} else if gotPercent != wantPercent {
			t.Fatalf("transLeftPercent(%d,%d) = %v, template %v", used, max, gotPercent, wantPercent)
		}
		if got, want := transClassName(gotPercent), templateTransClass(wantPercent); got != want {
			t.Fatalf("transClassName(%v) = %q, template %q", gotPercent, got, want)
		}
	}

	percents := []float32{0, 0.00001, 80, 80.1, 95, 95.1, 100}
	for _, percent := range percents {
		if got, want := serviceClassName(percent), templateClassName(percent); got != want {
			t.Fatalf("serviceClassName(%v) = %q, template %q", percent, got, want)
		}
	}

	divCases := [][2]int{{0, 0}, {1, 0}, {0, 4}, {3, 4}}
	for _, item := range divCases {
		if got, want := serviceDiv(item[0], item[1]), templateDiv(item[0], item[1]); got != want {
			t.Fatalf("serviceDiv(%d,%d) = %v, template %v", item[0], item[1], got, want)
		}
	}
	divU64Cases := [][2]uint64{{0, 0}, {1, 0}, {0, 4}, {3, 4}}
	for _, item := range divU64Cases {
		if got, want := serviceDivU64(item[0], item[1]), templateDivU64(item[0], item[1]); got != want {
			t.Fatalf("serviceDivU64(%d,%d) = %v, template %v", item[0], item[1], got, want)
		}
	}

	// 状态文案跟 GetStatusCode 同一套分界：大于 95 才是良好，正好 80 仍是故障。
	statusIDs := map[float32]string{
		0:    "StatusNoData",
		50:   "StatusDown",
		80:   "StatusDown",
		80.1: "StatusLowAvailability",
		95:   "StatusLowAvailability",
		95.1: "StatusGood",
		100:  "StatusGood",
	}
	for percent, want := range statusIDs {
		if got := statusMessageID(percent); got != want {
			t.Fatalf("statusMessageID(%v) = %q, want %q", percent, got, want)
		}
	}
}

func TestEmptyServerStatKeepsServerArray(t *testing.T) {
	servers := []*model.Server(nil)
	if servers == nil {
		servers = []*model.Server{}
	}
	raw, err := utils.Json.Marshal(Data{Now: 1, Servers: servers})
	if err != nil {
		t.Fatal(err)
	}
	raw = ensureServerStatArray(raw)
	var payload map[string]interface{}
	if err := utils.Json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	list, ok := payload["servers"].([]interface{})
	if !ok {
		t.Fatalf("empty server list is not an array: %s", raw)
	}
	if len(list) != 0 {
		t.Fatalf("empty server list changed: %s", raw)
	}
	fixed := ensureServerStatArray([]byte(`{"now":1}`))
	payload = map[string]interface{}{}
	if err := utils.Json.Unmarshal(fixed, &payload); err != nil {
		t.Fatal(err)
	}
	list, ok = payload["servers"].([]interface{})
	if !ok || len(list) != 0 {
		t.Fatalf("missing servers field was not restored: %s", fixed)
	}
}
