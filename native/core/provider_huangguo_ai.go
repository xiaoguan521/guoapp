package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Huangguo AI public JSON API client, synced 2026-12-30 from
// guoapp-modules/huangguoai v2.0.0 and kuoluoss/zhenguojian 0.9.7
// (provider_huangguo_ai.go, audited before porting).
//
// 上游自 2026-12-03 起改用公开 JSON 接口（旧 dx150-edge-v1 加密通道已停用）：
//   - 列表： GET  /api/videos?sort=hot&page=N&size=24
//   - 分类： GET  /api/videos/category/{route}?sort=hot&page=N&size=24
//   - 详情： GET  /api/videos/{id}
//   - 取流： POST /api/videos/{id}/episodes/{ep}/playback   body 必须是 {}
//   - 榜单： GET  /api/ranks/{hot|recommend|potential}
//
// 请求头需带 X-HG-Public-JSON: 1 与移动版 UA。镜像域名频繁轮换（社区项目几乎每日换），
// 这里内置当前健康镜像，并在连续失败时自动尝试走公开地址发布页发现新域名。
// 取流返回的 streams.main / hevc / preview 为标准 m3u8（AES-128），交既有 HLS 管线播放/下载。

// huangguoAIDefaultMirrors 为 2026-12-23 实测可用的公开镜像，按优先顺序排列。
// 任何条目都只是起点：运行时会记住成功主机，并通过地址发布页尝试发现新域名。
var huangguoAIDefaultMirrors = []string{
	"https://thu.tsfvpxodxtk.cc",
	"https://fdu.tegwqhtf.cc",
	"https://thu.lbvrhyir.cc",
	"https://pku.tegwqhtf.cc",
	"https://thu.ediayikma.cc",
}

// huangguoAIReleasePages 为公开的地址发布页（页面内可能含新域名）。
var huangguoAIReleasePages = []string{
	"https://huangguotv.github.io/",
	"https://huangguo88.pages.dev/",
	"https://huangguotv.gitlab.io/",
}

const (
	huangguoAIMirrorCacheFile = "huangguoai-mirrors.json"
	huangguoAIMirrorProbePath = "/api/videos?sort=hot&page=1&size=1"
	huangguoAIMirrorCacheMax  = 16
	huangguoAIMirrorCacheTTL  = 24 * time.Hour
	huangguoAIDiscoveryGap    = 2 * time.Minute
)

var reHTTPHost = regexp.MustCompile(`(?i)https?://([a-z0-9][a-z0-9.-]{3,80}\.[a-z]{2,})`)

var reScriptSrc = regexp.MustCompile(`(?i)<script[^>]+src\s*=\s*["']([^"']+)["']`)

// huangguoAIDiscoverMu 让同一进程内的并发失败请求只跑一轮发现/校验，避免重复抓页与重复写缓存。
var huangguoAIDiscoverMu sync.Mutex

// huangguoAIExcludedHostSuffixes 为发布页/脚本里出现但不可作为 API 镜像的宿主（发布页本身、统计、社媒）。
var huangguoAIExcludedHostSuffixes = []string{
	"github.io", "github.com", "githubusercontent.com", "pages.dev", "gitlab.io", "gitlab.com",
	"jsdelivr.net", "googleapis.com", "googletagmanager.com", "gstatic.com", "cloudflareinsights.com",
	"t.me", "x.com", "twitter.com", "tiktok.com", "youtube.com",
}

// isHuangguoAIMirrorHost 判断 host 是否属于黄果 AI 当前/历史轮换镜像域族。
func isHuangguoAIMirrorHost(host string) bool {
	host = strings.ToLower(host)
	for _, suffix := range []string{
		".tsfvpxodxtk.cc", ".tegwqhtf.cc", ".lbvrhyir.cc", ".ediayikma.cc", ".agdkczeyx.cc",
		".xxbgwypx.cc", ".tjyyjk.cn", ".bustvg.cn", ".hfdqcn.cn", ".huangguoai.com",
		".fsiczmhnrk.cc", ".rrnmegwguz.cc",
	} {
		if host == suffix[1:] || strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return host == "d2f1636icqru0f.cloudfront.net"
}

type huangguoAIClient struct {
	d            *Downloader
	probe        func(ctx context.Context, base string) bool
	mirrors      []string
	releasePages []string
	httpClient   *http.Client
}

func newHuangguoAIClient(d *Downloader) *huangguoAIClient {
	return &huangguoAIClient{d: d}
}

func (c *huangguoAIClient) defaultMirrors() []string {
	if c.mirrors != nil {
		return c.mirrors
	}
	return huangguoAIDefaultMirrors
}

func (c *huangguoAIClient) pages() []string {
	if c.releasePages != nil {
		return c.releasePages
	}
	return huangguoAIReleasePages
}

// clientWithTimeout 返回固定直连的 HTTP 客户端；自动化测试可注入假传输层，避免出网。
func (c *huangguoAIClient) clientWithTimeout(timeout time.Duration) *http.Client {
	if c.httpClient != nil {
		return c.httpClient
	}
	return huangguoAIDirectClient(timeout)
}

type huangguoAIMirrorCache struct {
	Hosts     []string  `json:"hosts"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// candidates 返回本次可尝试的镜像。显式配置（cfg.HuangguoAIURL）最优先；其次上次成功的主机；
// 再次从发布页发现且已通过健康校验的缓存域名；最后内置默认。
func (c *huangguoAIClient) candidates(ctx context.Context) []string {
	var out []string
	seen := map[string]bool{}
	add := func(raw string) {
		raw = strings.TrimRight(strings.TrimSpace(raw), "/")
		if raw == "" || seen[raw] {
			return
		}
		seen[raw] = true
		out = append(out, raw)
	}
	configured := strings.TrimRight(strings.TrimSpace(c.d.cfg.HuangguoAIURL), "/")
	if configured != "" {
		add(configured)
		// 测试夹具使用自定义地址时不混入真实站点，避免测试出网。
		return out
	}
	c.d.providerMu.Lock()
	preferred := c.d.providerHosts[sourceHuangguoAI]
	c.d.providerMu.Unlock()
	add(preferred)
	// 上次从发布页/脚本发现并已校验的域名比内置默认更新，排在默认之前（它们不在默认列表时才真正起作用）。
	for _, h := range c.cachedMirrors() {
		add(h)
	}
	for _, m := range c.defaultMirrors() {
		add(m)
	}
	return out
}

func appendUnique(list []string, value string) []string {
	if value == "" {
		return list
	}
	for _, v := range list {
		if v == value {
			return list
		}
	}
	return append(list, value)
}

// remember 记录成功主机，供后续请求优先使用。
func (c *huangguoAIClient) remember(base string) {
	if base == "" || strings.TrimRight(strings.TrimSpace(c.d.cfg.HuangguoAIURL), "/") != "" {
		return
	}
	base = strings.TrimRight(base, "/")
	c.d.providerMu.Lock()
	if c.d.providerHosts == nil {
		c.d.providerHosts = map[string]string{}
	}
	if c.d.providerHosts[sourceHuangguoAI] != base {
		c.d.providerHosts[sourceHuangguoAI] = base
	}
	c.d.providerMu.Unlock()
}

func (c *huangguoAIClient) configured() bool {
	return strings.TrimSpace(c.d.cfg.HuangguoAIURL) != ""
}

func normalizeMirrorBase(raw string) string {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil {
		return ""
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
}

// cachedMirrors 返回运行期发现并校验过的域名，加上磁盘缓存（按最近使用/最近校验顺序）。
func (c *huangguoAIClient) cachedMirrors() []string {
	c.d.providerMu.Lock()
	cached := append([]string(nil), c.d.discoveredProviderHosts[sourceHuangguoAI]...)
	c.d.providerMu.Unlock()
	for _, h := range c.loadMirrorCache() {
		cached = appendUnique(cached, h)
	}
	out := make([]string, 0, len(cached))
	for _, h := range cached {
		if base := normalizeMirrorBase(h); base != "" {
			out = appendUnique(out, base)
		}
	}
	return out
}

func (c *huangguoAIClient) mirrorCachePath() string {
	if c.d.cfg.dataDir == "" || c.configured() {
		return ""
	}
	return filepath.Join(c.d.cfg.dataDir, huangguoAIMirrorCacheFile)
}

// loadMirrorCache 读取已持久化的已校验域名；过期或坏文件一律当作没有缓存。
func (c *huangguoAIClient) loadMirrorCache() []string {
	path := c.mirrorCachePath()
	if path == "" {
		return nil
	}
	body, err := os.ReadFile(path)
	if err != nil || len(body) == 0 || len(body) > 64<<10 {
		return nil
	}
	var cache huangguoAIMirrorCache
	if json.Unmarshal(body, &cache) != nil {
		return nil
	}
	age := time.Since(cache.UpdatedAt)
	if cache.UpdatedAt.IsZero() || age < 0 || age > huangguoAIMirrorCacheTTL {
		return nil
	}
	out := make([]string, 0, len(cache.Hosts))
	for _, h := range cache.Hosts {
		if base := normalizeMirrorBase(h); base != "" && len(out) < huangguoAIMirrorCacheMax {
			out = appendUnique(out, base)
		}
	}
	return out
}

func (c *huangguoAIClient) saveMirrorCache(hosts []string) {
	path := c.mirrorCachePath()
	if path == "" {
		return
	}
	clean := make([]string, 0, len(hosts))
	for _, h := range hosts {
		if base := normalizeMirrorBase(h); base != "" {
			clean = appendUnique(clean, base)
		}
		if len(clean) >= huangguoAIMirrorCacheMax {
			break
		}
	}
	body, err := json.Marshal(huangguoAIMirrorCache{Hosts: clean, UpdatedAt: time.Now().UTC()})
	if err != nil {
		return
	}
	_ = writeNativeCacheFile(path, body)
}

type huangguoAIEnvelope struct {
	Data   json.RawMessage `json:"data"`
	Status int             `json:"status"`
	Msg    string          `json:"msg"`
}

// api 按候选镜像顺序请求，单个镜像短超时（失败立即换下一个）；当一轮候选全部失败时，
// 才从地址发布页/脚本发现新域名并做健康校验，校验通过的立即优先重试。
func (c *huangguoAIClient) api(ctx context.Context, method, path string, body []byte) (json.RawMessage, error) {
	discoveryTried := false
	attempted := map[string]bool{}
	candidates := c.candidates(ctx)
	for {
		triedAny := false
		for i := 0; i < len(candidates); i++ {
			base := candidates[i]
			if attempted[base] {
				continue
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			default:
			}
			attempted[base] = true
			triedAny = true
			if data, ok := c.tryOne(ctx, base, method, path, body); ok {
				c.remember(base)
				return data, nil
			}
		}
		if !triedAny {
			if len(attempted) == 0 {
				return nil, errors.New("黄果 AI 暂无可用镜像，请检查网络后重试")
			}
			break
		}
		// 一轮全部失败：若尚未尝试发现，先做一轮发现/健康校验；有新可用域名则重试。
		if !discoveryTried && !c.configured() {
			discoveryTried = true
			if discovered := c.discoverMirrors(ctx); len(discovered) > 0 {
				prefix := make([]string, 0, len(discovered)+len(candidates))
				for _, h := range discovered {
					prefix = appendUnique(prefix, h)
				}
				for _, h := range c.candidates(ctx) {
					prefix = appendUnique(prefix, h)
				}
				candidates = prefix
				continue
			}
		}
		break
	}
	if len(attempted) == 0 {
		return nil, errors.New("黄果 AI 暂无可用镜像，请检查网络后重试")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("黄果 AI 暂无可用镜像（已尝试 %d 个候选）：镜像域名可能已轮换或当前网络不可达，请稍后重试", len(attempted))
}

// tryOne 对单个镜像发起一次 API 请求；成功（HTTP 200 且 JSON status=1）返回 data。
func (c *huangguoAIClient) tryOne(ctx context.Context, base, method, path string, body []byte) (json.RawMessage, bool) {
	rawURL := base + path
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, rdr)
	if err != nil {
		return nil, false
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	req.Header.Set("X-HG-Public-JSON", "1")
	req.Header.Set("Referer", base+"/")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// 镜像对代理/VPN 出口不友好（实测常 EOF），独立站源固定直连；设置的有超时客户端。
	resp, err := c.clientWithTimeout(8 * time.Second).Do(req)
	if err != nil {
		return nil, false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	closeErr := resp.Body.Close()
	if err != nil || closeErr != nil || resp.StatusCode != http.StatusOK || len(raw) == 0 {
		return nil, false
	}
	var env huangguoAIEnvelope
	if json.Unmarshal(raw, &env) != nil || env.Status != 1 {
		return nil, false
	}
	if len(env.Data) == 0 {
		return json.RawMessage("null"), true
	}
	return env.Data, true
}

// huangguoAIDirectClient 供健康校验/发布页/脚本抓取使用：固定直连（镜像对代理出口不友好），单次超时短。
func huangguoAIDirectClient(timeout time.Duration) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	return &http.Client{Transport: tr, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func isExcludedMirrorHost(host string) bool {
	host = strings.ToLower(host)
	if host == "" || strings.ContainsAny(host, " _") {
		return true
	}
	for _, suffix := range huangguoAIExcludedHostSuffixes {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return true
		}
	}
	return false
}

// extractMirrorHosts 从发布页 HTML 或发布页脚本中提取可尝试的候选域名（按出现顺序去重，已剔除发布页/统计/社媒等无关宿主）。
func extractMirrorHosts(body string) []string {
	var out []string
	for _, m := range reHTTPHost.FindAllStringSubmatch(body, -1) {
		host := strings.ToLower(m[1])
		if isExcludedMirrorHost(host) {
			continue
		}
		out = appendUnique(out, "https://"+host)
	}
	return out
}

// releaseScriptURLs 返回发布页引用的同源脚本地址（仅 http/https 且与页面同宿）。
func releaseScriptURLs(page, body string) []string {
	base, err := url.Parse(page)
	if err != nil || base.Host == "" {
		return nil
	}
	var out []string
	for _, m := range reScriptSrc.FindAllStringSubmatch(body, -1) {
		ref := strings.TrimSpace(m[1])
		if ref == "" {
			continue
		}
		u, err := url.Parse(ref)
		if err != nil {
			continue
		}
		resolved := base.ResolveReference(u)
		if (resolved.Scheme != "https" && resolved.Scheme != "http") || !strings.EqualFold(resolved.Host, base.Host) {
			continue
		}
		resolved.Fragment = ""
		out = appendUnique(out, resolved.String())
	}
	return out
}

func (c *huangguoAIClient) getSmall(ctx context.Context, rawURL string, limit int64, timeout time.Duration) (string, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", false
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/javascript,*/*")
	resp, err := c.clientWithTimeout(timeout).Do(req)
	if err != nil {
		return "", false
	}
	b, readErr := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	closeErr := resp.Body.Close()
	if readErr != nil || closeErr != nil || resp.StatusCode != http.StatusOK || len(b) == 0 || int64(len(b)) > limit {
		return "", false
	}
	return string(b), true
}

func (c *huangguoAIClient) probeMirror(ctx context.Context, base string) bool {
	if c.probe != nil {
		return c.probe(ctx, base)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+huangguoAIMirrorProbePath, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	req.Header.Set("X-HG-Public-JSON", "1")
	req.Header.Set("Referer", base+"/")
	resp, err := c.clientWithTimeout(6 * time.Second).Do(req)
	if err != nil {
		return false
	}
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	closeErr := resp.Body.Close()
	if readErr != nil || closeErr != nil || resp.StatusCode != http.StatusOK || len(raw) == 0 {
		return false
	}
	var env huangguoAIEnvelope
	return json.Unmarshal(raw, &env) == nil && env.Status == 1
}

// discoverMirrors 在候选全部/连续失败时触发：抓地址发布页 HTML 及其引用的同源脚本（真实域名列表在 publish.js 一类脚本中），
// 提取候选逐个用轻量列表接口（size=1）校验 status=1 后，才写入运行期列表与磁盘缓存。返回已校验的可用域名。
func (c *huangguoAIClient) discoverMirrors(ctx context.Context) []string {
	if c.configured() {
		return nil
	}
	huangguoAIDiscoverMu.Lock()
	// 冷却期内（含并发请求等锁后）已有一次发现/校验结果，直接复用，避免每个失败请求都重抓页面。
	c.d.providerMu.Lock()
	existing := append([]string(nil), c.d.discoveredProviderHosts[sourceHuangguoAI]...)
	lastAttempt := c.d.huangguoAIDiscoveredAt
	c.d.providerMu.Unlock()
	if !lastAttempt.IsZero() && time.Since(lastAttempt) < huangguoAIDiscoveryGap {
		huangguoAIDiscoverMu.Unlock()
		out := make([]string, 0, len(existing))
		for _, h := range existing {
			if base := normalizeMirrorBase(h); base != "" {
				out = appendUnique(out, base)
			}
		}
		return out
	}
	// 发现/校验完成后才记attempt时间：等锁的并发请求拿到的是本轮已校验结果，不会再跑一轮。
	defer func() {
		if ctx.Err() == nil {
			c.d.providerMu.Lock()
			c.d.huangguoAIDiscoveredAt = time.Now()
			c.d.providerMu.Unlock()
		}
		huangguoAIDiscoverMu.Unlock()
	}()
	// 同一 Downloader 上并发失败请求等待期间，前一个请求可能已完成一次发现（attempt 已刷新），这里复查一次避免重复抓页。
	c.d.providerMu.Lock()
	existing = append([]string(nil), c.d.discoveredProviderHosts[sourceHuangguoAI]...)
	lastAttempt = c.d.huangguoAIDiscoveredAt
	c.d.providerMu.Unlock()
	if !lastAttempt.IsZero() && time.Since(lastAttempt) < huangguoAIDiscoveryGap {
		out := make([]string, 0, len(existing))
		for _, h := range existing {
			if base := normalizeMirrorBase(h); base != "" {
				out = appendUnique(out, base)
			}
		}
		return out
	}
	var rawCandidates []string
	seen := map[string]bool{}
	add := func(list []string) {
		for _, v := range list {
			base := normalizeMirrorBase(v)
			if base == "" || seen[base] {
				continue
			}
			seen[base] = true
			rawCandidates = append(rawCandidates, base)
		}
	}
	for _, page := range c.pages() {
		if ctx.Err() != nil {
			return nil
		}
		html, ok := c.getSmall(ctx, page, 256<<10, 5*time.Second)
		if !ok {
			continue
		}
		add(extractMirrorHosts(html))
		for _, scriptURL := range releaseScriptURLs(page, html) {
			if ctx.Err() != nil {
				return nil
			}
			script, ok := c.getSmall(ctx, scriptURL, 512<<10, 5*time.Second)
			if !ok {
				continue
			}
			add(extractMirrorHosts(script))
		}
	}
	if len(rawCandidates) == 0 {
		return nil
	}
	// 并发校验候选，每个 6 秒超时；任一失败不影响其它候选。
	results := make([]bool, len(rawCandidates))
	var wg sync.WaitGroup
	for i, candidate := range rawCandidates {
		wg.Add(1)
		go func(index int, base string) {
			defer wg.Done()
			results[index] = c.probeMirror(ctx, base)
		}(i, candidate)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil
	}
	var healthy []string
	for i, candidate := range rawCandidates {
		if results[i] {
			healthy = append(healthy, candidate)
		}
	}
	c.d.providerMu.Lock()
	if c.d.discoveredProviderHosts == nil {
		c.d.discoveredProviderHosts = map[string][]string{}
	}
	c.d.discoveredProviderHosts[sourceHuangguoAI] = healthy
	c.d.providerMu.Unlock()
	if len(healthy) == 0 {
		c.saveMirrorCache(nil)
		return nil
	}
	c.saveMirrorCache(healthy)
	return healthy
}

// ---- 列表/分类 ----

type huangguoAIListPage struct {
	Items      []map[string]any `json:"items"`
	Pagination struct {
		Page  int `json:"page"`
		Pages int `json:"pages"`
		Total int `json:"total"`
	} `json:"pagination"`
}

func huangguoAIParseList(data json.RawMessage) ([]Drama, bool, error) {
	var payload huangguoAIListPage
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, false, errors.New("黄果 AI 列表数据格式无效")
	}
	var items []Drama
	for _, row := range payload.Items {
		if drama, ok := huangguoAIDramaFrom(row, ""); ok {
			items = append(items, drama)
		}
	}
	more := payload.Pagination.Pages > 0 && payload.Pagination.Page > 0 && payload.Pagination.Page < payload.Pagination.Pages
	if payload.Pagination.Pages == 0 && len(items) >= 24 {
		more = true
	}
	return items, more, nil
}

func huangguoAIDramaFrom(row map[string]any, category string) (Drama, bool) {
	id := firstNonEmpty(mapString(row, "id"), mapString(row, "video_id"))
	if id == "" || !rankingSourceID.MatchString(id) {
		return Drama{}, false
	}
	title := firstNonEmpty(mapString(row, "title"), mapString(row, "name"), id)
	cover := mapString(row, "cover", "cover_url", "coverUrl")
	desc := mapString(row, "description", "desc", "intro")
	count := firstNonEmpty(mapString(row, "episode_count", "episodeCount", "total_episodes", "totalEpisodes"), huangguoMapEpisodes(row))
	score := mapString(row, "score")
	if score != "" && !strings.Contains(score, "分") {
		score += "分"
	}
	tags := mapStringSlice(row, "tags")
	if category == "" {
		category = firstNonEmpty(mapString(row, "category_name", "cate_name", "category"), "短剧")
	}
	finished := strings.EqualFold(mapString(row, "is_finished"), "true") || mapString(row, "is_finished") == "1"
	remark := ""
	if finished {
		remark = "全" + count + "集"
	} else if count != "" {
		remark = "更新至 " + count + " 集"
	}
	releaseStatus := "ongoing"
	if finished {
		releaseStatus = "finished"
	}
	return Drama{
		ID: providerDramaID(sourceHuangguoAI, id), Source: sourceHuangguoAI, SourceID: id,
		Title: title, Name: title, Desc: desc, Intro: desc, Cover: cover, CoverURL: cover,
		TotalEpisode: count, EpisodeCount: count, CategoryName: category, ChannelName: "黄果短剧",
		Remark: remark, Score: score, Tags: tags, ReleaseStatus: releaseStatus,
		Heat: mapString(row, "hot"),
	}, true
}

// fetchList 取列表（全部或按分类）。
func (c *huangguoAIClient) fetchList(ctx context.Context, page int, category string) ([]Drama, bool, error) {
	if page < 1 {
		page = 1
	}
	var path string
	if category == "" {
		path = fmt.Sprintf("/api/videos?sort=hot&page=%d&size=24", page)
	} else {
		path = fmt.Sprintf("/api/videos/category/%s?sort=hot&page=%d&size=24", url.PathEscape(category), page)
	}
	raw, err := c.api(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, false, err
	}
	return huangguoAIParseList(raw)
}

// ---- 详情 ----

func huangguoAIDetailFrom(data json.RawMessage, sourceID string) (Drama, []Chapter, error) {
	var d struct {
		ID            any      `json:"id"`
		Title         string   `json:"title"`
		Cover         string   `json:"cover"`
		Description   string   `json:"description"`
		Score         any      `json:"score"`
		Tags          []string `json:"tags"`
		EpisodeCount  any      `json:"episode_count"`
		TotalEpisodes any      `json:"total_episodes"`
		IsFinished    any      `json:"is_finished"`
		Episodes      []struct {
			EpNum    int    `json:"ep_num"`
			Title    string `json:"title"`
			Duration any    `json:"duration"`
			Status   any    `json:"status"`
		} `json:"episodes"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		return Drama{}, nil, errors.New("黄果 AI 详情数据格式无效")
	}
	if strings.TrimSpace(d.Title) == "" {
		d.Title = "短剧"
	}
	count := firstNonEmpty(fmt.Sprint(d.EpisodeCount), fmt.Sprint(d.TotalEpisodes))
	if count == "<nil>" || count == "" || count == "0" {
		count = strconv.Itoa(len(d.Episodes))
	}
	finished := d.IsFinished == true
	releaseStatus := "ongoing"
	if finished {
		releaseStatus = "finished"
	}
	score := fmt.Sprint(d.Score)
	if score == "<nil>" {
		score = ""
	}
	if score != "" && !strings.Contains(score, "分") {
		score += "分"
	}
	drama := Drama{
		ID: providerDramaID(sourceHuangguoAI, sourceID), Source: sourceHuangguoAI, SourceID: sourceID,
		Title: d.Title, Name: d.Title, Desc: d.Description, Intro: d.Description,
		Cover: d.Cover, CoverURL: d.Cover, TotalEpisode: count, EpisodeCount: count,
		CategoryName: "短剧", ChannelName: "黄果短剧", Score: score, Tags: d.Tags, ReleaseStatus: releaseStatus,
	}
	chapters := make([]Chapter, 0, len(d.Episodes))
	for _, ep := range d.Episodes {
		if ep.EpNum <= 0 {
			continue
		}
		title := strings.TrimSpace(ep.Title)
		if title == "" {
			title = fmt.Sprintf("第%d集", ep.EpNum)
		}
		epNum := strconv.Itoa(ep.EpNum)
		chapters = append(chapters, Chapter{
			ID: providerChapterID(sourceHuangguoAI, sourceID, epNum), Source: sourceHuangguoAI,
			Title: title, CurrentEpisode: json.RawMessage(epNum),
		})
	}
	if len(chapters) == 0 {
		return drama, nil, nil
	}
	sortProviderChapters(chapters)
	return drama, uniqueChapters(chapters), nil
}

func (c *huangguoAIClient) fetchDetail(ctx context.Context, sourceID string) (Drama, []Chapter, error) {
	sourceID = strings.TrimPrefix(strings.Trim(strings.TrimSpace(sourceID), "/"), "detail/")
	if sourceID == "" {
		return Drama{}, nil, errors.New("无效的黄果 AI 剧集 ID")
	}
	raw, err := c.api(ctx, http.MethodGet, "/api/videos/"+url.PathEscape(sourceID), nil)
	if err != nil {
		return Drama{}, nil, err
	}
	return huangguoAIDetailFrom(raw, sourceID)
}

// ---- 取流 ----

// resolveHuangguoAIMedia 对单集取 m3u8 地址（main → hevc → preview），body 必须为 {}。
func (d *Downloader) resolveHuangguoAIMedia(ctx context.Context, sourceID, epNum string) (providerMedia, error) {
	if epNum == "" {
		return providerMedia{}, errors.New("黄果 AI 集数无效")
	}
	c := newHuangguoAIClient(d)
	path := "/api/videos/" + url.PathEscape(sourceID) + "/episodes/" + url.PathEscape(epNum) + "/playback"
	raw, err := c.api(ctx, http.MethodPost, path, []byte("{}"))
	if err != nil {
		return providerMedia{}, err
	}
	var payload struct {
		Streams map[string]string `json:"streams"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil || payload.Streams == nil {
		return providerMedia{}, errors.New("黄果 AI 未返回有效播放地址")
	}
	pick := firstNonEmpty(payload.Streams["main"], payload.Streams["hevc"], payload.Streams["preview"])
	if pick == "" {
		return providerMedia{}, errors.New("黄果 AI 当前剧集未返回播放地址")
	}
	u, err := url.Parse(pick)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return providerMedia{}, errors.New("黄果 AI 播放地址格式无效")
	}
	// 旧部分 CDN（*.tjyyjk.cn）证书过期：仅该域名的 m3u8 降级 http（社区模块 v1.0.18 实测结论）。
	if strings.HasSuffix(strings.ToLower(u.Hostname()), "tjyyjk.cn") && u.Scheme == "https" {
		u.Scheme = "http"
	}
	referer := "https://huangguoai.com/"
	d.providerMu.Lock()
	if preferred := d.providerHosts[sourceHuangguoAI]; preferred != "" {
		referer = strings.TrimRight(preferred, "/") + "/"
	} else if configured := strings.TrimRight(strings.TrimSpace(d.cfg.HuangguoAIURL), "/"); configured != "" {
		referer = configured + "/"
	}
	d.providerMu.Unlock()
	media := providerMedia{URL: u.String(), Referer: referer}
	var playlist, finalURL string
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-time.After(time.Duration(attempt) * 350 * time.Millisecond):
			case <-ctx.Done():
				return providerMedia{}, ctx.Err()
			}
		}
		playlist, finalURL, lastErr = d.fetchMediaPlaylist(ctx, media.URL, media.Referer)
		if lastErr == nil {
			break
		}
	}
	err = lastErr
	if err != nil {
		return providerMedia{}, fmt.Errorf("黄果 AI 获取播放列表失败: %v", err)
	}
	if !strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(playlist, "\ufeff")), "#EXTM3U") {
		return providerMedia{}, errors.New("黄果 AI 未返回有效 M3U8，链接可能已失效")
	}
	media.Playlist = playlist
	media.URL = finalURL
	if dur := m3u8Duration(playlist); dur > 0 {
		media.Duration = dur
	}
	return media, nil
}

// ---- 分类/搜索 ----

func (c *huangguoAIClient) fetchCategories(ctx context.Context) ([]nativeCategory, error) {
	raw, err := c.api(ctx, http.MethodGet, "/api/site/categories/video", nil)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, errors.New("黄果 AI 分类数据格式无效")
	}
	var categories []nativeCategory
	seen := map[string]bool{}
	for _, row := range payload.Items {
		id := mapString(row, "route")
		name := mapString(row, "name")
		if id == "" || name == "" || seen[id] || len([]rune(name)) > 24 || !rankingSourceID.MatchString(id) {
			continue
		}
		seen[id] = true
		categories = append(categories, nativeCategory{ID: id, Name: name})
	}
	if len(categories) == 0 {
		return nil, errors.New("黄果 AI 未返回有效分类")
	}
	return categories, nil
}

func (c *huangguoAIClient) fetchSearch(ctx context.Context, query string, page int) ([]Drama, bool, error) {
	if page < 1 {
		page = 1
	}
	path := fmt.Sprintf("/api/search?q=%s&page=%d&size=20", url.QueryEscape(query), page)
	raw, err := c.api(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, false, err
	}
	return huangguoAIParseList(raw)
}
