package core

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// hongguoAlbumID 取红果「同一部剧不同季」的权威关联键。
//
// 为什么需要它：系列归组过去只看剧名（规范化后相等），但红果同一系列的剧名会漂移——
// 实测《空间囤货！末世求生》系列：第 1 季叫「空间囤货！我有四合院末世求生」（无后缀），
// 第 2/3/4 季叫「空间囤货！末世求生我有四合院第N季」，第 5 季又叫「空间囤货！末世求生第五季」。
// 三个不同的 base，靠剧名永远拼不成一个系列。
//
// 数据源给的真键：
//   - 详情 /novel/player/video_detail/v1/ 的 data.video_data.related_album_id
//     （实测五季全为 7699702143464262680）
//   - 搜索综合 tab 的 cell 长按元数据 selection_dislike_report_extra.album_id（同一个值）
//
// 单部剧没有这个字段（实测《聚宝盆》《聚宝盆，穷途尽处是富贵》都为空），
// 所以「空」是有意义的信号：不要用别的字段去猜。
func hongguoAlbumID(vd map[string]any) string {
	id := mapString(vd, "related_album_id", "album_id")
	if id == "" || !hongguoNumericID.MatchString(id) {
		return ""
	}
	return id
}

// hongguoSeriesAlbumFromCell 只取 metadata 里标了「同系列」的 album_id。
//
// 长按菜单里有两类 album：selection_head="同系列"（真系列，各季共享）
// 和 selection_head="同作品改编"（同一 IP 的漫剧/真人版，不是同一部剧的各季）。
// 后者如果混进来，会把不相干的改编作品并成一个系列，所以这里必须区分。
func hongguoSeriesAlbumFromCell(row map[string]any) string {
	action, ok := row["cell_long_press_action"].(map[string]any)
	if !ok {
		return ""
	}
	for _, item := range anyList(action["new_long_press_action_card_playlet"]) {
		entry, _ := item.(map[string]any)
		if mapString(entry, "selection_head") != "同系列" {
			continue
		}
		extra, _ := entry["selection_dislike_report_extra"].(map[string]any)
		if album := mapString(extra, "album_id"); hongguoNumericID.MatchString(album) {
			return album
		}
	}
	return ""
}

// hongguoAlbumKey 把「站源 + album」组成归组键；没有 album 时返回空，
// 调用方据此退回原来的剧名判据（绝不用空 album 把不相干的剧并到一起）。
func hongguoAlbumKey(source, albumID string) string {
	albumID = strings.TrimSpace(albumID)
	if albumID == "" {
		return ""
	}
	return source + "|album:" + albumID
}

const (
	// 给搜索结果补 album 时最多查几部详情、最多花多久。
	// 实测单次详情约 1 秒，并发也压不下去（上游按请求限速），
	// 5 部约 5 秒；超预算就放弃，退回按剧名归组（不会伪造季号）。
	hongguoAlbumLookupMax    = 8
	hongguoAlbumLookupBudget = 14 * time.Second
	hongguoAlbumLookupConc   = 4
	// 综合 tab：cell 的长按元数据里带「同系列」album_id，一次请求补首页那几条。
	hongguoSearchAlbumTab = "11"
)

// album 记忆：同一部剧的 album 不会变，查一次就够，避免每次进详情都重新请求。
var hongguoAlbumMemo struct {
	sync.RWMutex
	values map[string]string
}

func hongguoAlbumMemoGet(id string) (string, bool) {
	hongguoAlbumMemo.RLock()
	defer hongguoAlbumMemo.RUnlock()
	value, ok := hongguoAlbumMemo.values[id]
	return value, ok
}

func hongguoAlbumMemoPut(id, album string) {
	hongguoAlbumMemo.Lock()
	defer hongguoAlbumMemo.Unlock()
	if hongguoAlbumMemo.values == nil {
		hongguoAlbumMemo.values = map[string]string{}
	}
	if len(hongguoAlbumMemo.values) >= 2048 {
		hongguoAlbumMemo.values = map[string]string{}
	}
	hongguoAlbumMemo.values[id] = album
}

// enrichHongguoSearchAlbums 给搜索结果补上 album。
//
// 为什么必须补：搜索实际走的是联想名称接口，那里没有 album；
// 而同一系列的剧名会漂移（实测 S1 无后缀、S5 少了「我有四合院」），
// 只按剧名永远拼不成完整系列。album 是数据源的权威系列键。
//
// 两种来源配合，先便宜后准确：
//  1. 综合 tab（tab_type=11）一页 6 条，cell 的长按元数据里有 album_id，
//     一次请求就能填掉一半（实测 S1/S2/S3）；但首页不一定含全部季，
//     翻页很慢（4 页 8 秒且仍只有 1/5），所以只取第一页。
//  2. 剩下没填上的逐个查详情（每部约 1 秒，最多 4 并发 + 14 秒预算）。
//
// 只在详情页查系列时才调用（input.Albums），搜索页不补——用户要求保持原来的响应速度。
// 超预算就放弃，调用方退回按剧名归组：宁可不完整，也不伪造季号。
func (downloader *Downloader) enrichHongguoSearchAlbums(ctx context.Context, keyword string, entry *hongguoSearchEntry) {
	if len(entry.Dramas) == 0 {
		return
	}
	pending := make([]int, 0, len(entry.Dramas))
	seasonal := 0
	for index := range entry.Dramas {
		drama := &entry.Dramas[index]
		if drama.AlbumID != "" || drama.Source != sourceHongguo || drama.SourceID == "" {
			continue
		}
		if album, ok := hongguoAlbumMemoGet(drama.SourceID); ok {
			drama.AlbumID = album
			continue
		}
		if _, part, _, _ := hongguoSearchSeason(drama.DisplayTitle()); part > 0 {
			seasonal++
		}
		pending = append(pending, index)
	}
	// 没有带季后缀的，就没有多季迹象：不必花请求去查。
	if seasonal == 0 || len(pending) == 0 {
		return
	}
	wanted := make(map[string]bool, len(pending))
	for _, index := range pending {
		wanted[entry.Dramas[index].SourceID] = true
	}
	ctx, cancel := context.WithTimeout(ctx, hongguoAlbumLookupBudget)
	defer cancel()
	downloader.fillAlbumsFromSearchTab(ctx, keyword, entry, wanted)
	remaining := make([]int, 0, len(pending))
	for _, index := range pending {
		if entry.Dramas[index].AlbumID == "" {
			remaining = append(remaining, index)
		}
	}
	if len(remaining) > hongguoAlbumLookupMax {
		remaining = remaining[:hongguoAlbumLookupMax]
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, hongguoAlbumLookupConc)
	for _, index := range remaining {
		id := entry.Dramas[index].SourceID
		wg.Add(1)
		go func(index int, id string) {
			defer wg.Done()
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				return
			}
			album, err := downloader.hongguoAlbumOf(ctx, id)
			if err != nil || album == "" {
				return
			}
			hongguoAlbumMemoPut(id, album)
			entry.Dramas[index].AlbumID = album
		}(index, id)
	}
	wg.Wait()
}

// fillAlbumsFromSearchTab 用综合 tab 的第一页补 album（一次请求，覆盖首页那几条）。
// 失败静默：这只是省请求的捷径，准确性由后面的详情查询兜底。
func (downloader *Downloader) fillAlbumsFromSearchTab(ctx context.Context, keyword string, entry *hongguoSearchEntry, wanted map[string]bool) {
	if keyword == "" {
		return
	}
	query := url.Values{"query": {keyword}, "offset": {"0"}, "count": {"10"}, "tab_type": {hongguoSearchAlbumTab}}
	result, err := downloader.hongguoAppRequest(ctx, http.MethodGet, hongguoSearchTabPath, query, nil)
	if err != nil {
		return
	}
	var tab map[string]any
	for _, item := range anyList(result["search_tabs"]) {
		if candidate, _ := item.(map[string]any); mapString(candidate, "tab_type") == hongguoSearchAlbumTab {
			tab = candidate
		}
	}
	if tab == nil {
		return
	}
	found := make(map[string]string, len(wanted))
	for _, cell := range anyList(tab["data"]) {
		row, _ := cell.(map[string]any)
		bookID := mapString(row, "book_id", "search_result_id")
		if bookID == "" || !wanted[bookID] || found[bookID] != "" {
			continue
		}
		if album := hongguoSeriesAlbumFromCell(row); album != "" {
			found[bookID] = album
		}
	}
	for index := range entry.Dramas {
		if entry.Dramas[index].AlbumID != "" {
			continue
		}
		if album := found[entry.Dramas[index].SourceID]; album != "" {
			entry.Dramas[index].AlbumID = album
			hongguoAlbumMemoPut(entry.Dramas[index].SourceID, album)
		}
	}
}

// hongguoAlbumOf 查一部剧的 album（详情接口的 related_album_id）。
func (downloader *Downloader) hongguoAlbumOf(ctx context.Context, seriesID string) (string, error) {
	result, err := downloader.hongguoAppRequest(ctx, http.MethodPost, "/novel/player/video_detail/v1/", nil, map[string]any{"series_id": seriesID})
	if err != nil {
		return "", err
	}
	data, _ := result["data"].(map[string]any)
	video, _ := data["video_data"].(map[string]any)
	return hongguoAlbumID(video), nil
}
