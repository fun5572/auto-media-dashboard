package collectors

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"auto-media-dashboard/internal/config"
	"auto-media-dashboard/internal/state"
)

type DownloadsCollector struct {
	cfg      config.Config
	qbClient *http.Client
	arClient *http.Client
	qbAuthMu sync.Mutex
	qbAuthed atomic.Bool
}

func NewDownloadsCollector(cfg config.Config) *DownloadsCollector {
	jar, _ := cookiejar.New(nil)
	transport := &http.Transport{
		MaxIdleConns:        40,
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     90 * time.Second,
	}
	return &DownloadsCollector{
		cfg: cfg,
		qbClient: &http.Client{
			CheckRedirect: rejectServiceRedirect,
			Transport:     transport,
			Jar:           jar,
			Timeout:       4 * time.Second,
		},
		arClient: &http.Client{
			CheckRedirect: rejectServiceRedirect,
			Transport:     transport,
			Timeout:       4 * time.Second,
		},
	}
}

func (d *DownloadsCollector) Collect(ctx context.Context) (state.QBState, state.Aria2State, []state.DownloadItem) {
	var (
		wg      sync.WaitGroup
		qbState state.QBState
		qbItems []state.DownloadItem
		arState state.Aria2State
		arItems []state.DownloadItem
	)

	wg.Add(2)
	go func() {
		defer wg.Done()
		qbState, qbItems = d.collectQB(ctx)
	}()
	go func() {
		defer wg.Done()
		arState, arItems = d.collectAria2(ctx)
	}()
	wg.Wait()

	items := make([]state.DownloadItem, 0, len(qbItems)+len(arItems))
	items = append(items, qbItems...)
	items = append(items, arItems...)
	return qbState, arState, items
}

func (d *DownloadsCollector) loginQB(ctx context.Context) error {
	d.qbAuthMu.Lock()
	defer d.qbAuthMu.Unlock()

	form := url.Values{}
	form.Set("username", d.cfg.QBUser)
	form.Set("password", d.cfg.QBPass)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.cfg.QBURL+"/api/v2/auth/login", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", d.cfg.QBURL)
	resp, err := d.qbClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	if resp.StatusCode != http.StatusNoContent && (resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Ok.")) {
		return fmt.Errorf("qBittorrent 认证失败 (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	d.qbAuthed.Store(true)
	return nil
}

func (d *DownloadsCollector) doQB(ctx context.Context, method, path string, body io.Reader, contentType string) (*http.Response, float64, error) {
	if !d.qbAuthed.Load() && d.cfg.QBUser != "" && d.cfg.QBPass != "" {
		_ = d.loginQB(ctx)
	}

	makeReq := func() (*http.Request, error) {
		var r io.Reader
		if body != nil {
			if seeker, ok := body.(io.ReadSeeker); ok {
				_, _ = seeker.Seek(0, io.SeekStart)
			}
			r = body
		}
		req, err := http.NewRequestWithContext(ctx, method, d.cfg.QBURL+path, r)
		if err != nil {
			return nil, err
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		req.Header.Set("Referer", d.cfg.QBURL)
		return req, nil
	}

	start := time.Now()
	req, err := makeReq()
	if err != nil {
		return nil, 0, err
	}
	resp, err := d.qbClient.Do(req)
	if err != nil {
		return nil, float64(time.Since(start).Microseconds()) / 1000.0, err
	}
	if (resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized) && d.cfg.QBUser != "" && d.cfg.QBPass != "" {
		resp.Body.Close()
		if err := d.loginQB(ctx); err != nil {
			return nil, float64(time.Since(start).Microseconds()) / 1000.0, err
		}
		req2, err := makeReq()
		if err != nil {
			return nil, 0, err
		}
		resp, err = d.qbClient.Do(req2)
		if err != nil {
			return nil, float64(time.Since(start).Microseconds()) / 1000.0, err
		}
	}
	lat := float64(int(float64(time.Since(start).Microseconds())/100.0)) / 10.0
	return resp, lat, nil
}

func (d *DownloadsCollector) collectQB(ctx context.Context) (state.QBState, []state.DownloadItem) {
	st := state.QBState{
		Configured:   d.cfg.QBURL != "" && (d.cfg.QBPass != "" || d.cfg.QBUser != ""),
		ExternalPort: d.cfg.QBExternalPort,
	}
	if !st.Configured {
		return st, nil
	}

	type rawTransfer struct {
		DlInfoSpeed      int64  `json:"dl_info_speed"`
		UpInfoSpeed      int64  `json:"up_info_speed"`
		DlInfoData       int64  `json:"dl_info_data"`
		UpInfoData       int64  `json:"up_info_data"`
		DhtNodes         int    `json:"dht_nodes"`
		ConnectionStatus string `json:"connection_status"`
	}
	type rawTorrent struct {
		Hash       string  `json:"hash"`
		Name       string  `json:"name"`
		Size       int64   `json:"size"`
		Completed  int64   `json:"completed"`
		Progress   float64 `json:"progress"`
		DlSpeed    int64   `json:"dlspeed"`
		UpSpeed    int64   `json:"upspeed"`
		ETA        int64   `json:"eta"`
		State      string  `json:"state"`
		NumSeeds   int     `json:"num_seeds"`
		NumLeechs  int     `json:"num_leechs"`
		Ratio      float64 `json:"ratio"`
		Category   string  `json:"category"`
		SavePath   string  `json:"save_path"`
		AddedOn    int64   `json:"added_on"`
	}

	var (
		wg       sync.WaitGroup
		transfer rawTransfer
		torrents []rawTorrent
		lat      float64
		tErr     error
	)

	wg.Add(2)
	go func() {
		defer wg.Done()
		resp, l, err := d.doQB(ctx, http.MethodGet, "/api/v2/transfer/info", nil, "")
		lat = l
		if err != nil {
			tErr = err
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 300 {
			tErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			return
		}
		_ = json.NewDecoder(resp.Body).Decode(&transfer)
	}()
	go func() {
		defer wg.Done()
		resp, _, err := d.doQB(ctx, http.MethodGet, "/api/v2/torrents/info?sort=added_on&reverse=true&limit=100", nil, "")
		if err != nil {
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode == 200 {
			_ = json.NewDecoder(resp.Body).Decode(&torrents)
		}
	}()
	wg.Wait()

	st.LatencyMs = lat
	if tErr != nil {
		st.Error = tErr.Error()
		return st, nil
	}

	st.Online = true
	st.DlSpeed = transfer.DlInfoSpeed
	st.UlSpeed = transfer.UpInfoSpeed
	st.DlTotal = transfer.DlInfoData
	st.UlTotal = transfer.UpInfoData
	st.DhtNodes = transfer.DhtNodes
	st.ConnectionStatus = transfer.ConnectionStatus

	items := make([]state.DownloadItem, 0, len(torrents))
	for _, t := range torrents {
		normState := normalizeQBState(t.State)
		switch normState {
		case "downloading":
			st.DownloadingCount++
			st.ActiveCount++
		case "seeding":
			st.SeedingCount++
			if t.UpSpeed > 0 {
				st.ActiveCount++
			}
		case "paused":
			st.PausedCount++
		}
		items = append(items, state.DownloadItem{
			ID:        t.Hash,
			Source:    "qb",
			Name:      t.Name,
			Size:      t.Size,
			Completed: t.Completed,
			Progress:  float64(int(t.Progress*1000)) / 10,
			DlSpeed:   t.DlSpeed,
			UlSpeed:   t.UpSpeed,
			ETA:       t.ETA,
			State:     normState,
			RawState:  t.State,
			Seeds:     t.NumSeeds,
			Peers:     t.NumLeechs,
			Ratio:     float64(int(t.Ratio*100)) / 100,
			Category:  t.Category,
			SavePath:  t.SavePath,
			AddedOn:   t.AddedOn,
			IsAdult:   isAdultDownload(t.Category, t.SavePath),
		})
	}
	return st, items
}

func isAdultDownload(category, savePath string) bool {
	c := strings.ToLower(strings.TrimSpace(category))
	if c == "adult" || c == "jav" {
		return true
	}
	sp := strings.ToLower(savePath)
	return strings.Contains(sp, "/adult") || strings.Contains(sp, "private/jav")
}

func normalizeQBState(s string) string {
	switch s {
	case "downloading", "metaDL", "forcedDL", "allocating", "checkingDL", "queuedDL", "stalledDL":
		return "downloading"
	case "uploading", "forcedUP", "stalledUP", "queuedUP", "checkingUP":
		return "seeding"
	case "pausedDL", "pausedUP", "stoppedDL", "stoppedUP":
		return "paused"
	case "error", "missingFiles":
		return "error"
	default:
		return "queued"
	}
}

func (d *DownloadsCollector) aria2Call(ctx context.Context, method string, params ...interface{}) (json.RawMessage, float64, error) {
	fullParams := make([]interface{}, 0, len(params)+1)
	if d.cfg.Aria2Secret != "" && method != "system.multicall" {
		fullParams = append(fullParams, "token:"+d.cfg.Aria2Secret)
	}
	fullParams = append(fullParams, params...)

	payload := map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      "dash",
		"method":  method,
		"params":  fullParams,
	}
	raw, _ := json.Marshal(payload)
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.cfg.Aria2URL, bytes.NewReader(raw))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := d.arClient.Do(req)
	lat := float64(int(float64(time.Since(start).Microseconds())/100.0)) / 10.0
	if err != nil {
		return nil, lat, err
	}
	defer resp.Body.Close()

	var rpcResp struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rpcResp); err != nil {
		return nil, lat, err
	}
	if rpcResp.Error != nil {
		return nil, lat, fmt.Errorf("Aria2 RPC %d: %s", rpcResp.Error.Code, rpcResp.Error.Message)
	}
	return rpcResp.Result, lat, nil
}

func (d *DownloadsCollector) collectAria2(ctx context.Context) (state.Aria2State, []state.DownloadItem) {
	st := state.Aria2State{
		Configured:   d.cfg.Aria2URL != "" && d.cfg.Aria2Secret != "",
		ExternalPort: d.cfg.AriaNgExternalPort,
	}
	if !st.Configured {
		return st, nil
	}

	tok := func(args ...interface{}) []interface{} {
		out := []interface{}{"token:" + d.cfg.Aria2Secret}
		return append(out, args...)
	}

	calls := []map[string]interface{}{
		{"methodName": "aria2.getGlobalStat", "params": tok()},
		{"methodName": "aria2.tellActive", "params": tok()},
		{"methodName": "aria2.tellWaiting", "params": tok(0, 30)},
		{"methodName": "aria2.tellStopped", "params": tok(0, 15)},
		{"methodName": "aria2.getVersion", "params": tok()},
	}

	resRaw, lat, err := d.aria2Call(ctx, "system.multicall", calls)
	st.LatencyMs = lat
	if err != nil {
		st.Error = err.Error()
		return st, nil
	}

	var multi [][]json.RawMessage
	if err := json.Unmarshal(resRaw, &multi); err != nil || len(multi) < 5 {
		st.Error = "Aria2 返回格式异常"
		return st, nil
	}
	st.Online = true

	// 0: getGlobalStat
	if len(multi[0]) > 0 {
		var gs struct {
			DownloadSpeed string `json:"downloadSpeed"`
			UploadSpeed   string `json:"uploadSpeed"`
			NumActive     string `json:"numActive"`
			NumWaiting    string `json:"numWaiting"`
			NumStopped    string `json:"numStopped"`
		}
		if json.Unmarshal(multi[0][0], &gs) == nil {
			st.DlSpeed, _ = strconv.ParseInt(gs.DownloadSpeed, 10, 64)
			st.UlSpeed, _ = strconv.ParseInt(gs.UploadSpeed, 10, 64)
			st.NumActive, _ = strconv.Atoi(gs.NumActive)
			st.NumWaiting, _ = strconv.Atoi(gs.NumWaiting)
			st.NumStopped, _ = strconv.Atoi(gs.NumStopped)
		}
	}

	// 4: getVersion
	if len(multi[4]) > 0 {
		var ver struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(multi[4][0], &ver) == nil {
			st.Version = ver.Version
		}
	}

	type aria2Task struct {
		GID             string `json:"gid"`
		Status          string `json:"status"`
		TotalLength     string `json:"totalLength"`
		CompletedLength string `json:"completedLength"`
		DownloadSpeed   string `json:"downloadSpeed"`
		UploadSpeed     string `json:"uploadSpeed"`
		Connections     string `json:"connections"`
		NumSeeders      string `json:"numSeeders"`
		Dir             string `json:"dir"`
		ErrorMessage    string `json:"errorMessage"`
		Bittorrent      *struct {
			Info *struct {
				Name string `json:"name"`
			} `json:"info"`
		} `json:"bittorrent"`
		Files []struct {
			Path string `json:"path"`
			URIs []struct {
				URI string `json:"uri"`
			} `json:"uris"`
		} `json:"files"`
	}

	var items []state.DownloadItem
	for idx := 1; idx <= 3; idx++ {
		if len(multi[idx]) == 0 {
			continue
		}
		var list []aria2Task
		if json.Unmarshal(multi[idx][0], &list) != nil {
			continue
		}
		for _, t := range list {
			total, _ := strconv.ParseInt(t.TotalLength, 10, 64)
			comp, _ := strconv.ParseInt(t.CompletedLength, 10, 64)
			dl, _ := strconv.ParseInt(t.DownloadSpeed, 10, 64)
			ul, _ := strconv.ParseInt(t.UploadSpeed, 10, 64)
			seeds, _ := strconv.Atoi(t.NumSeeders)
			peers, _ := strconv.Atoi(t.Connections)

			pct := 0.0
			if total > 0 {
				pct = float64(int(float64(comp)/float64(total)*1000)) / 10
			}
			var eta int64
			if dl > 0 && total > comp {
				eta = (total - comp) / dl
			}
			name := t.GID
			if t.Bittorrent != nil && t.Bittorrent.Info != nil && t.Bittorrent.Info.Name != "" {
				name = t.Bittorrent.Info.Name
			} else if len(t.Files) > 0 {
				if p := t.Files[0].Path; p != "" {
					parts := strings.Split(p, "/")
					name = parts[len(parts)-1]
				} else if len(t.Files[0].URIs) > 0 {
					name = t.Files[0].URIs[0].URI
				}
			}

			norm := "queued"
			switch t.Status {
			case "active":
				norm = "downloading"
			case "paused":
				norm = "paused"
			case "complete":
				norm = "completed"
			case "error":
				norm = "error"
			case "waiting":
				norm = "queued"
			}

			items = append(items, state.DownloadItem{
				ID:        t.GID,
				Source:    "aria2",
				Name:      name,
				Size:      total,
				Completed: comp,
				Progress:  pct,
				DlSpeed:   dl,
				UlSpeed:   ul,
				ETA:       eta,
				State:     norm,
				RawState:  t.Status,
				Seeds:     seeds,
				Peers:     peers,
				SavePath:  t.Dir,
				ErrorMsg:  t.ErrorMessage,
				IsAdult:   isAdultDownload("", t.Dir),
			})
		}
	}

	return st, items
}

// --- Interactive Download Actions ---

func (d *DownloadsCollector) AddDownload(ctx context.Context, source, targetURL, savePath, category string) error {
	switch source {
	case "qb", "":
		if d.cfg.QBURL == "" {
			return fmt.Errorf("qBittorrent 未配置")
		}
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		_ = w.WriteField("urls", targetURL)
		if savePath != "" {
			_ = w.WriteField("savepath", savePath)
		}
		if category != "" {
			_ = w.WriteField("category", category)
		}
		_ = w.Close()

		resp, _, err := d.doQB(ctx, http.MethodPost, "/api/v2/torrents/add", bytes.NewReader(buf.Bytes()), w.FormDataContentType())
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 300 {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
			return fmt.Errorf("qBittorrent 添加失败 (%d): %s", resp.StatusCode, string(b))
		}
		return nil

	case "aria2":
		if d.cfg.Aria2Secret == "" {
			return fmt.Errorf("Aria2 未配置")
		}
		opts := map[string]interface{}{}
		if savePath != "" {
			opts["dir"] = savePath
		}
		_, _, err := d.aria2Call(ctx, "aria2.addUri", []string{targetURL}, opts)
		return err

	default:
		return fmt.Errorf("未知下载器: %s", source)
	}
}

func (d *DownloadsCollector) ControlDownload(ctx context.Context, source, action, id string) error {
	switch source {
	case "qb":
		hashes := id
		if action == "pause_all" || action == "resume_all" {
			hashes = "all"
		}
		sendForm := func(path string, extra map[string]string) (int, error) {
			form := url.Values{}
			form.Set("hashes", hashes)
			for k, v := range extra {
				form.Set(k, v)
			}
			resp, _, err := d.doQB(ctx, http.MethodPost, path, strings.NewReader(form.Encode()), "application/x-www-form-urlencoded")
			if err != nil {
				return 0, err
			}
			defer resp.Body.Close()
			return resp.StatusCode, nil
		}

		switch action {
		case "pause", "pause_all":
			code, err := sendForm("/api/v2/torrents/stop", nil)
			if err == nil && code == http.StatusNotFound {
				code, err = sendForm("/api/v2/torrents/pause", nil)
			}
			if err != nil {
				return err
			}
			if code >= 300 {
				return fmt.Errorf("qBittorrent 暂停返回 HTTP %d", code)
			}
			return nil
		case "resume", "resume_all":
			code, err := sendForm("/api/v2/torrents/start", nil)
			if err == nil && code == http.StatusNotFound {
				code, err = sendForm("/api/v2/torrents/resume", nil)
			}
			if err != nil {
				return err
			}
			if code >= 300 {
				return fmt.Errorf("qBittorrent 恢复返回 HTTP %d", code)
			}
			return nil
		case "recheck":
			code, err := sendForm("/api/v2/torrents/recheck", nil)
			if err != nil {
				return err
			}
			if code >= 300 {
				return fmt.Errorf("qBittorrent 校验返回 HTTP %d", code)
			}
			return nil
		case "delete":
			code, err := sendForm("/api/v2/torrents/delete", map[string]string{"deleteFiles": "false"})
			if err != nil {
				return err
			}
			if code >= 300 {
				return fmt.Errorf("qBittorrent 删除返回 HTTP %d", code)
			}
			return nil
		case "delete_with_files":
			code, err := sendForm("/api/v2/torrents/delete", map[string]string{"deleteFiles": "true"})
			if err != nil {
				return err
			}
			if code >= 300 {
				return fmt.Errorf("qBittorrent 删除返回 HTTP %d", code)
			}
			return nil
		default:
			return fmt.Errorf("不支持的操作: %s", action)
		}

	case "aria2":
		switch action {
		case "pause":
			_, _, err := d.aria2Call(ctx, "aria2.pause", id)
			return err
		case "resume":
			_, _, err := d.aria2Call(ctx, "aria2.unpause", id)
			return err
		case "pause_all":
			_, _, err := d.aria2Call(ctx, "aria2.pauseAll")
			return err
		case "resume_all":
			_, _, err := d.aria2Call(ctx, "aria2.unpauseAll")
			return err
		case "delete", "delete_with_files":
			_, _, err := d.aria2Call(ctx, "aria2.remove", id)
			if err != nil {
				_, _, err2 := d.aria2Call(ctx, "aria2.removeDownloadResult", id)
				return err2
			}
			return nil
		default:
			return fmt.Errorf("Aria2 不支持的操作: %s", action)
		}

	default:
		return fmt.Errorf("未知下载器: %s", source)
	}
}
