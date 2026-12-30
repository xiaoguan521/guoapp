package core

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type providerMedia struct {
	credentials *providerMediaCredentials
	URL         string
	Referer     string
	Duration    time.Duration
	Playlist    string
	HLSKey      []byte
	CENCKey     []byte
	Quality     int
	Variants    []providerMedia
}

func (d *Downloader) providerBaseURL(source string) string {
	source = canonicalProviderSource(source)
	var configured, fallback string
	switch source {
	case sourceHuangguoAI:
		configured, fallback = d.cfg.HuangguoAIURL, huangguoAIBaseURL
		if configured != "" && huangguoAIIsDeprecatedRoute(configured) {
			configured = ""
		}
	case sourceHuangguoVideo:
		configured, fallback = d.cfg.HuangguoVideoURL, huangguoVideoBaseURL
	case sourceHuangdou:
		configured, fallback = d.cfg.HuangdouURL, huangdouBaseURL
	case sourceHongguo:
		configured, fallback = d.cfg.HongguoURL, hongguoBaseURL
	case sourceHuangju:
		configured, fallback = d.cfg.HuangjuURL, huangjuBaseURL
	case sourceYeguo:
		configured, fallback = d.cfg.YeguoURL, yeguoBaseURL
	case sourceDSD:
		configured, fallback = d.cfg.DSDURL, dsdBaseURL
	default:
		if spec, found := duanjuSourceSpecFor(source); found {
			return d.duanjuBaseURL(spec.ID)
		}
		fallback = "https://d2pypzndaqisk.cloudfront.net"
	}
	return strings.TrimRight(firstNonEmpty(configured, fallback), "/")
}

func providerSourceForURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	switch {
	case host == "huangguoai.com" || host == "huangguoai.ai" || huangguoAIIsContentHost(host) || isHuangguoAIMirrorHost(host):
		return sourceHuangguoAI
	case host == "huangguo.video":
		return sourceHuangguoVideo
	case host == "ferncider.cc" || host == "onyxripple.cc" || host == "reeflumen.cc" ||
		host == "niniharbor.top" || host == "halomeadow.top" || host == "larksummit.icu" ||
		host == "tideember.cc" || host == "xqjurgek.top":
		return sourceHuangdou
	case host == "hongguoduanju.com" || host == "www.hongguoduanju.com":
		return sourceHongguo
	case host == "huangju.net" || host == "www.huangju.net" || host == "api.huangju.net":
		return sourceHuangju
	case yeguoHostMatches(host):
		return sourceYeguo
	case host == "dsd.com.se" || host == "www.dsd.com.se" ||
		host == "dsd901.lol" || host == "www.dsd901.lol" ||
		host == "dsd901.com" || host == "www.dsd901.com":
		return sourceDSD
	default:
		return duanjuSourceForHost(host)
	}
}

func (d *Downloader) providerURLCandidates(raw string) []string {
	source := providerSourceForURL(raw)
	if source == "" || source == sourceHuangju || source == sourceYeguo || isDuanjuProviderSource(source) {
		return []string{raw}
	}
	parsed, _ := url.Parse(raw)
	d.providerMu.Lock()
	preferred := d.providerHosts[source]
	routes := append([]string(nil), d.huangguoAIRoutes...)
	d.providerMu.Unlock()
	var candidates []string
	seen := map[string]bool{}
	add := func(candidate string) {
		if candidate != "" && !seen[candidate] {
			seen[candidate] = true
			candidates = append(candidates, candidate)
		}
	}
	add(rehostProviderURL(parsed, preferred))
	configured := d.providerBaseURL(source)
	if source == sourceHuangguoAI && !huangguoAIIsContentRoute(configured) {
		for _, route := range routes {
			add(rehostProviderURL(parsed, route))
		}
		if len(candidates) > 0 {
			return candidates
		}
	}
	add(rehostProviderURL(parsed, configured))
	if source == sourceHuangguoAI {
		for _, route := range routes {
			add(rehostProviderURL(parsed, route))
		}
	}
	if providerSourceForURL(configured) == "" {
		return candidates
	}
	for _, candidate := range providerURLCandidates(raw) {
		add(candidate)
	}
	return candidates
}

func (d *Downloader) resolveProviderMedia(ctx context.Context, task Task) (providerMedia, error) {
	chapter := task.Chapter
	chapter.Source = canonicalProviderSource(chapter.Source)
	if chapter.Source == "" {
		chapter.Source = sourceFromDramaID(task.DramaID)
	}
	if chapter.Source == sourceCloudFront {
		return d.resolveLegacyMedia(ctx, task)
	}
	if chapter.Source == sourceHuangju {
		return d.resolveHuangjuMedia(ctx, task)
	}
	if chapter.Source == sourceYeguo {
		return d.resolveYeguoMedia(ctx, task)
	}
	if chapter.Source == sourceDSD {
		return d.resolveDSDMedia(ctx, task)
	}
	if isDuanjuProviderSource(chapter.Source) {
		return d.resolveDuanjuMedia(ctx, task)
	}
	if strings.HasPrefix(chapter.VideoURL, "hongguo-cenc://") {
		return d.resolveHongguoMedia(ctx, task)
	}
	if chapter.PageURL == "" && (chapter.Source == sourceHuangguoAI || chapter.Source == sourceHuangguoVideo) {
		if source, sourceID, valid := splitProviderDramaID(task.DramaID); valid {
			_, chapters, err := d.GetHuangguoChapters(ctx, source, sourceID)
			if err != nil {
				return providerMedia{}, fmt.Errorf("刷新旧任务播放地址失败: %w", err)
			}
			matched := false
			for _, fresh := range chapters {
				if fresh.ID == chapter.ID || chapterEpisodeNumber(fresh, 0) == chapterEpisodeNumber(chapter, task.Index) {
					chapter = fresh
					matched = true
					break
				}
			}
			if !matched {
				return providerMedia{}, fmt.Errorf("原章节已变化，请更新该合集后重新下载")
			}
		}
	}
	media := providerMedia{URL: chapter.VideoURL, Referer: firstNonEmpty(chapter.Referer, d.providerBaseURL(chapter.Source)+"/")}
	if chapter.Source == sourceHuangdou {
		_, sourceID, valid := splitProviderDramaID(task.DramaID)
		if valid {
			sequence, err := strconv.Atoi(chapter.EpisodeString(task.Index))
			if err != nil || sequence < 1 {
				return providerMedia{}, fmt.Errorf("黄豆集数无效")
			}
			client := newHuangdouAPIClient(d)
			media, err = d.resolveHuangdouPlayback(ctx, client, sourceID, sequence)
			if err != nil {
				return providerMedia{}, err
			}
			media.Referer = client.host + "/home"
		}
	}
	if chapter.Source == sourceHuangguoAI {
		if _, sourceID, valid := splitProviderDramaID(task.DramaID); valid {
			if resolved, err := d.resolveHuangguoAIMedia(ctx, sourceID, chapter.EpisodeString(task.Index)); err == nil {
				media = resolved
				chapter.PageURL = ""
			}
		}
	}
	if chapter.PageURL != "" && (chapter.Source == sourceHuangguoAI || chapter.Source == sourceHuangguoVideo) {
		responses := &playbackResponseURLs{}
		pageContext := context.WithValue(ctx, playbackResponseURLsKey{}, responses)
		pageURL := chapter.PageURL
		if chapter.Source == sourceHuangguoAI {
			sourceID := ""
			if _, parsedID, ok := splitProviderDramaID(task.DramaID); ok {
				sourceID = parsedID
			}
			if sourceID == "" {
				return providerMedia{}, fmt.Errorf("黄果播放页缺少有效剧集 ID")
			}
			episode := chapter.EpisodeString(task.Index)
			base := d.huangguoAIContentBaseURL(ctx)
			pageURL = huangguoAIPlaybackPageURL(base, sourceID, episode)
			pageContext = context.WithValue(pageContext, providerTextValidatorKey{}, providerTextValidator(func(body, effectiveURL string) error {
				if err := validateHuangguoAIPlaybackPage(body, effectiveURL, sourceID, episode); err != nil {
					return err
				}
				if mediaURL := parseAIVideoURL(body, effectiveURL); !isProviderHTTPMediaURL(mediaURL) {
					return errors.New("黄果播放页未返回有效播放地址")
				}
				return nil
			}))
		}
		body, err := d.fetchProviderText(pageContext, pageURL, media.Referer)
		if err != nil {
			return providerMedia{}, err
		}
		if actual, ok := responses.values.Load(pageURL); ok {
			pageURL = actual.(string)
		}
		if chapter.Source == sourceHuangguoAI {
			media.URL = parseAIVideoURL(body, pageURL)
		} else {
			media.URL = parseDataHLS(body, pageURL)
		}
		media.Referer = pageURL
	}
	if !isProviderHTTPMediaURL(media.URL) {
		return providerMedia{}, fmt.Errorf("%s 未返回有效播放地址，请刷新章节或确认站点访问权限", chapter.Source)
	}
	parsed, _ := url.Parse(media.URL)
	if strings.HasSuffix(strings.ToLower(parsed.Path), ".m3u8") {
		selected, err := d.fetchMediaPlaylistForMedia(ctx, media)
		if err != nil {
			return providerMedia{}, fmt.Errorf("获取播放列表失败: %w", err)
		}
		if !strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(selected.Playlist, "\ufeff")), "#EXTM3U") {
			return providerMedia{}, fmt.Errorf("站点未返回有效 M3U8，可能需要登录或链接已失效")
		}
		media = selected
	}
	return media, nil
}
