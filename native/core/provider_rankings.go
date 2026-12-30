package core

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

const rankingCacheTTL = 5 * time.Minute

type rankingBoard struct {
	ID          string `json:"id"`
	Source      string `json:"source"`
	Name        string `json:"name"`
	Description string `json:"description"`
	path        string
	upstreamKey string
}

var rankingBoards = []rankingBoard{
	{ID: "hongguo-hot", Source: sourceHongguo, Name: "总热播榜", Description: "红果观看、互动等综合热度；每日更新。", path: "hot-drama", upstreamKey: "hongguo"},
	{ID: "hongguo-real", Source: sourceHongguo, Name: "真人剧榜", Description: "红果真人剧热播榜；每日更新。", path: "hot-real-drama", upstreamKey: "real"},
	{ID: "hongguo-comic", Source: sourceHongguo, Name: "漫剧榜", Description: "红果漫剧热播榜；每日更新。", path: "hot-comic-drama", upstreamKey: "comic"},
	{ID: "hongguo-ai", Source: sourceHongguo, Name: "AI剧榜", Description: "红果 AI 剧热播榜；每日更新。", path: "hot-ai-drama", upstreamKey: "ai"},
	{ID: "huangdou-all", Source: sourceHuangdou, Name: "总榜", Description: "黄豆短剧总榜，保留站点返回的顺序。", upstreamKey: "all"},
	{ID: "huangdou-mogai", Source: sourceHuangdou, Name: "魔改榜", Description: "黄豆站点魔改榜。", upstreamKey: "mogai"},
	{ID: "huangdou-search", Source: sourceHuangdou, Name: "搜索榜", Description: "黄豆站点搜索榜。", upstreamKey: "search"},
	{ID: "huangdou-favorite", Source: sourceHuangdou, Name: "收藏榜", Description: "黄豆站点收藏榜。", upstreamKey: "favorite"},
	{ID: "huangdou-finish", Source: sourceHuangdou, Name: "完结榜", Description: "黄豆站点完结榜。", upstreamKey: "finish"},
	{ID: "huangguo-hot", Source: sourceHuangguoAI, Name: "热播榜", Description: "黄果站点热播 TOP 20；每日更新。", path: "hot"},
	{ID: "huangguo-recommend", Source: sourceHuangguoAI, Name: "推荐榜", Description: "黄果站点推荐 TOP 20。", path: "recommend"},
	{ID: "huangguo-potential", Source: sourceHuangguoAI, Name: "潜力榜", Description: "黄果站点潜力 TOP 20。", path: "potential"},
	{ID: "huangju-hot", Source: sourceHuangju, Name: "热门榜", Description: "剧果目录热门顺序，按源站返回顺序展示。"},
	{ID: "huangju-new", Source: sourceHuangju, Name: "最新榜", Description: "剧果最新目录顺序，按源站返回顺序展示。", path: huangjuNewestCategory},
	{ID: "yeguo-recommend", Source: sourceYeguo, Name: "目录榜", Description: "野果默认目录顺序，按源站返回顺序展示。"},
	{ID: "dsd-catalog", Source: sourceDSD, Name: "目录榜", Description: "帝果分类目录聚合顺序，按源站返回顺序展示。"},
	{ID: "yaguo-rank", Source: sourceYaguo, Name: "榜单", Description: "芽果站点官方一级榜单，按源站返回顺序展示。", path: "9"},
	{ID: "yaguo-theater", Source: sourceYaguo, Name: "剧场榜", Description: "芽果剧场默认顺序，按源站返回顺序展示。", path: "1"},
	{ID: "maoguo-recommend", Source: sourceMaoguo, Name: "推荐榜", Description: "猫果推荐顺序，按源站返回顺序展示。", path: "0"},
	{ID: "fanguo-urban", Source: sourceFanguo, Name: "都市榜", Description: "饭果都市分类顺序，按源站返回顺序展示。", path: "都市"},
	{ID: "fanguo-sweet", Source: sourceFanguo, Name: "甜宠榜", Description: "饭果甜宠分类顺序，按源站返回顺序展示。", path: "甜宠"},
	{ID: "fanguo-counter", Source: sourceFanguo, Name: "逆袭榜", Description: "饭果逆袭分类顺序，按源站返回顺序展示。", path: "逆袭"},
	{ID: "guanguo-catalog", Source: sourceGuanguo, Name: "目录榜", Description: "观果默认目录顺序，按源站返回顺序展示。"},
	{ID: "heguo-sweet", Source: sourceHeguo, Name: "甜宠榜", Description: "河果甜宠分类顺序，按源站返回顺序展示。", path: "462"},
	{ID: "heguo-xianxia", Source: sourceHeguo, Name: "古装仙侠榜", Description: "河果古装仙侠分类顺序，按源站返回顺序展示。", path: "1102"},
	{ID: "heguo-romance", Source: sourceHeguo, Name: "现代言情榜", Description: "河果现代言情分类顺序，按源站返回顺序展示。", path: "1145"},
	{ID: "xingguo-recommend", Source: sourceXingguo, Name: "推荐榜", Description: "星果推荐位顺序，按源站返回顺序展示。", path: "1287"},
	{ID: "huaguo-drama", Source: sourceHuaguo, Name: "短剧榜", Description: "花果短剧分类顺序，按源站返回顺序展示。", path: "27"},
	{ID: "wuguo-urban", Source: sourceWuguo, Name: "都市榜", Description: "伍果都市分类顺序，按源站返回顺序展示。", path: "都市"},
	{ID: "wuguo-counter", Source: sourceWuguo, Name: "逆袭榜", Description: "伍果逆袭分类顺序，按源站返回顺序展示。", path: "逆袭"},
	{ID: "wuguo-travel", Source: sourceWuguo, Name: "穿越榜", Description: "伍果穿越分类顺序，按源站返回顺序展示。", path: "穿越"},
	{ID: "wuguo-female", Source: sourceWuguo, Name: "女频榜", Description: "伍果女频分类顺序，按源站返回顺序展示。", path: "女频"},
	{ID: "wuguo-male", Source: sourceWuguo, Name: "男频榜", Description: "伍果男频分类顺序，按源站返回顺序展示。", path: "男频"},
	{ID: "chaoguo-hot", Source: sourceChaoguo, Name: "热播榜", Description: "超短剧站点官方热播榜，按站点播放量排序。", upstreamKey: "rank"},
	{ID: "chaoguo-mainstream", Source: sourceChaoguo, Name: "主流剧情榜", Description: "超短剧主流剧情分类顺序，按源站返回顺序展示。", path: "class:mainstream"},
	{ID: "chaoguo-adult", Source: sourceChaoguo, Name: "成人向榜", Description: "超短剧成人向分类顺序，按源站返回顺序展示。", path: "class:adult"},
	{ID: "chaoguo-anime", Source: sourceChaoguo, Name: "动漫风格榜", Description: "超短剧动漫风格分类顺序，按源站返回顺序展示。", path: "class:anime_ip"},
	{ID: "chaoguo-urban", Source: sourceChaoguo, Name: "都市榜", Description: "超短剧都市题材顺序，按源站返回顺序展示。", path: "tag:都市"},
	{ID: "chaoguo-counter", Source: sourceChaoguo, Name: "逆袭榜", Description: "超短剧逆袭题材顺序，按源站返回顺序展示。", path: "tag:逆袭"},
	{ID: "chaoguo-costume", Source: sourceChaoguo, Name: "古风榜", Description: "超短剧古风题材顺序，按源站返回顺序展示。", path: "tag:古风"},
	{ID: "chaoguo-travel", Source: sourceChaoguo, Name: "穿越榜", Description: "超短剧穿越题材顺序，按源站返回顺序展示。", path: "tag:穿越"},
	{ID: "miguo-short", Source: sourceMiguo, Name: "短剧榜", Description: "大米星球短剧分类顺序，按源站返回顺序展示。", path: "36"},
	{ID: "miguo-series", Source: sourceMiguo, Name: "电视剧榜", Description: "大米星球电视剧分类顺序，按源站返回顺序展示。", path: "21"},
	{ID: "miguo-movie", Source: sourceMiguo, Name: "电影榜", Description: "大米星球电影分类顺序，按源站返回顺序展示。", path: "20"},
	{ID: "miguo-anime", Source: sourceMiguo, Name: "动漫榜", Description: "大米星球动漫分类顺序，按源站返回顺序展示。", path: "22"},
	{ID: "miguo-variety", Source: sourceMiguo, Name: "综艺榜", Description: "大米星球综艺分类顺序，按源站返回顺序展示。", path: "23"},
	{ID: "miguo-netflix", Source: sourceMiguo, Name: "Netflix榜", Description: "大米星球站点 Netflix 专区顺序，按源站返回顺序展示。", path: "netflix"},
	{ID: "shuangguo-all", Source: sourceShuangguo, Name: "全部榜", Description: "爽果短剧网全部内容顺序，按源站返回顺序展示。", path: "all"},
	{ID: "shuangguo-reversal", Source: sourceShuangguo, Name: "反转爽文榜", Description: "爽果反转爽文题材顺序，按源站返回顺序展示。", path: "反转爽文"},
	{ID: "shuangguo-costume", Source: sourceShuangguo, Name: "古装仙侠榜", Description: "爽果古装仙侠题材顺序，按源站返回顺序展示。", path: "古装仙侠"},
	{ID: "shuangguo-female", Source: sourceShuangguo, Name: "女频恋爱榜", Description: "爽果女频恋爱题材顺序，按源站返回顺序展示。", path: "女频恋爱"},
	{ID: "shuangguo-era", Source: sourceShuangguo, Name: "年代穿越榜", Description: "爽果年代穿越题材顺序，按源站返回顺序展示。", path: "年代穿越"},
	{ID: "shuangguo-romance", Source: sourceShuangguo, Name: "现代言情榜", Description: "爽果现代言情题材顺序，按源站返回顺序展示。", path: "现代言情"},
	{ID: "shuangguo-urban", Source: sourceShuangguo, Name: "现代都市榜", Description: "爽果现代都市题材顺序，按源站返回顺序展示。", path: "现代都市"},
	{ID: "shuangguo-short", Source: sourceShuangguo, Name: "短剧榜", Description: "爽果短剧题材顺序，按源站返回顺序展示。", path: "短剧"},
	{ID: "yanguo-japan", Source: sourceYanguo, Name: "日本榜", Description: "艳果日本分类顺序，按源站返回顺序展示。", path: "44"},
	{ID: "yanguo-domestic", Source: sourceYanguo, Name: "国产榜", Description: "艳果国产分类顺序，按源站返回顺序展示。", path: "46"},
	{ID: "yanguo-subtitle", Source: sourceYanguo, Name: "字幕榜", Description: "艳果中文字幕分类顺序，按源站返回顺序展示。", path: "53"},
	{ID: "taoguo-domestic", Source: sourceTaoguo, Name: "国产榜", Description: "桃果国产精品分类顺序，按源站返回顺序展示。", path: "1"},
	{ID: "taoguo-japan", Source: sourceTaoguo, Name: "日本榜", Description: "桃果日本无码分类顺序，按源站返回顺序展示。", path: "14"},
	{ID: "taoguo-subtitle", Source: sourceTaoguo, Name: "字幕榜", Description: "桃果中文字幕分类顺序，按源站返回顺序展示。", path: "25"},
	{ID: "youguo-japan", Source: sourceYouguo, Name: "日本榜", Description: "柚果日本AV分类顺序，按源站返回顺序展示。", path: "22"},
	{ID: "youguo-subtitle", Source: sourceYouguo, Name: "字幕榜", Description: "柚果中文字幕分类顺序，按源站返回顺序展示。", path: "23"},
	{ID: "youguo-face", Source: sourceYouguo, Name: "换脸榜", Description: "柚果AI换脸分类顺序，按源站返回顺序展示。", path: "45"},
	{ID: "liuguo-face", Source: sourceLiuguo, Name: "换脸榜", Description: "榴果明星换脸分类顺序，按源站返回顺序展示。", path: "10"},
	{ID: "liuguo-domestic", Source: sourceLiuguo, Name: "国产榜", Description: "榴果国产精品分类顺序，按源站返回顺序展示。", path: "3"},
	{ID: "liuguo-subtitle", Source: sourceLiuguo, Name: "字幕榜", Description: "榴果中文字幕分类顺序，按源站返回顺序展示。", path: "23"},
	{ID: "meiguo-picks", Source: sourceMeiguo, Name: "精品榜", Description: "美果精品推荐分类顺序，按源站返回顺序展示。", path: "4"},
	{ID: "meiguo-subtitle", Source: sourceMeiguo, Name: "字幕榜", Description: "美果中文字幕分类顺序，按源站返回顺序展示。", path: "3"},
	{ID: "meiguo-japan", Source: sourceMeiguo, Name: "日韩榜", Description: "美果日韩专区分类顺序，按源站返回顺序展示。", path: "6"},
	{ID: "chengguo-japan", Source: sourceChengguo, Name: "日韩榜", Description: "城果日韩电影分类顺序，按源站返回顺序展示。", path: "1"},
	{ID: "chengguo-west", Source: sourceChengguo, Name: "欧美榜", Description: "城果欧美视频分类顺序，按源站返回顺序展示。", path: "2"},
	{ID: "chengguo-anime", Source: sourceChengguo, Name: "动漫榜", Description: "城果动漫精品分类顺序，按源站返回顺序展示。", path: "4"},
	{ID: "xiaoguo-asia", Source: sourceXiaoguo, Name: "亚洲榜", Description: "宵果亚洲情色分类顺序，按源站返回顺序展示。", path: "1"},
	{ID: "yingguo-japan", Source: sourceYingguo, Name: "日本榜", Description: "樱果日本中字分类顺序，按源站返回顺序展示。", path: "28"},
	{ID: "yingguo-domestic", Source: sourceYingguo, Name: "国产榜", Description: "樱果国产精品分类顺序，按源站返回顺序展示。", path: "20"},
	{ID: "luguo-domestic", Source: sourceLuguo, Name: "国产榜", Description: "露果国产精品分类顺序，按源站返回顺序展示。", path: "26"},
	{ID: "luguo-japan", Source: sourceLuguo, Name: "日本榜", Description: "露果日本中字分类顺序，按源站返回顺序展示。", path: "51"},
	{ID: "liguo-domestic", Source: sourceLiguo, Name: "国产榜", Description: "荔果国产分类顺序，按源站返回顺序展示。", path: "20"},
	{ID: "liguo-japan", Source: sourceLiguo, Name: "日本榜", Description: "荔果日本有码分类顺序，按源站返回顺序展示。", path: "21"},
	{ID: "juguo-subtitle", Source: sourceJuguo, Name: "字幕榜", Description: "橘果中文字幕分类顺序，按源站返回顺序展示。", path: "66"},
	{ID: "juguo-relatives", Source: sourceJuguo, Name: "乱伦榜", Description: "橘果家庭乱伦分类顺序，按源站返回顺序展示。", path: "636"},
	{ID: "zaoguo-domestic", Source: sourceZaoguo, Name: "国产榜", Description: "枣果国产视频分类顺序，按源站返回顺序展示。", path: "29"},
	{ID: "zaoguo-subtitle", Source: sourceZaoguo, Name: "字幕榜", Description: "枣果中文字幕分类顺序，按源站返回顺序展示。", path: "32"},
	{ID: "mangguo-top", Source: sourceMangguo, Name: "推荐榜", Description: "芒果视频二区分类顺序，按源站返回顺序展示。", path: "20"},
	{ID: "mangguo-west", Source: sourceMangguo, Name: "欧美榜", Description: "芒果欧美系列分类顺序，按源站返回顺序展示。", path: "40"},
}

type rankingItem struct {
	Rank   int    `json:"rank"`
	Drama  Drama  `json:"drama"`
	Metric string `json:"metric,omitempty"`
}

type rankingPage struct {
	BoardID     string        `json:"boardId"`
	Page        int           `json:"page"`
	Items       []rankingItem `json:"items"`
	HasMore     bool          `json:"hasMore"`
	TotalPages  int           `json:"totalPages,omitempty"`
	UpdatedText string        `json:"updatedText,omitempty"`
	FetchedAt   time.Time     `json:"fetchedAt"`
	Stale       bool          `json:"stale,omitempty"`
	Warning     string        `json:"warning,omitempty"`
}

type rankingCall struct {
	done chan struct{}
	page rankingPage
	err  error
}

type rankingCache struct {
	mu      sync.Mutex
	pages   map[string]rankingPage
	pending map[string]*rankingCall
}

func findRankingBoard(id string) (rankingBoard, bool) {
	for _, board := range rankingBoards {
		if board.ID == id {
			return board, true
		}
	}
	return rankingBoard{}, false
}

func cloneRankingPage(page rankingPage) rankingPage {
	page.Items = append([]rankingItem{}, page.Items...)
	return page
}

func singlePageRankingBoard(board rankingBoard) bool {
	return board.Source == sourceHuangguoAI || board.Source == sourceDSD
}

func rankingDramaWithoutImages(drama Drama) Drama {
	drama.Cover, drama.CoverURL, drama.CoverURLSnake = nil, nil, nil
	drama.Image, drama.ImageURL, drama.ImageURLSnake = nil, nil, nil
	drama.Img, drama.Pic, drama.Picture = nil, nil, nil
	drama.Poster, drama.Thumb, drama.Thumbnail = nil, nil, nil
	return drama
}

func (d *Downloader) loadRankingPage(ctx context.Context, board rankingBoard, page int, refresh bool) (rankingPage, error) {
	key := board.ID + ":" + strconv.Itoa(page)
	cache := &d.rankings
	cache.mu.Lock()
	if cache.pages == nil {
		cache.pages = map[string]rankingPage{}
		cache.pending = map[string]*rankingCall{}
	}
	cached, exists := cache.pages[key]
	if exists && !refresh && time.Since(cached.FetchedAt) >= 0 && time.Since(cached.FetchedAt) < rankingCacheTTL {
		cache.mu.Unlock()
		return cloneRankingPage(cached), nil
	}
	if pending := cache.pending[key]; pending != nil {
		cache.mu.Unlock()
		select {
		case <-ctx.Done():
			return rankingPage{}, ctx.Err()
		case <-pending.done:
			if (errors.Is(pending.err, context.Canceled) || errors.Is(pending.err, context.DeadlineExceeded)) && ctx.Err() == nil {
				return d.loadRankingPage(ctx, board, page, refresh)
			}
			return cloneRankingPage(pending.page), pending.err
		}
	}
	pending := &rankingCall{done: make(chan struct{})}
	cache.pending[key] = pending
	cache.mu.Unlock()

	result, err := d.fetchRankingPage(ctx, board, page)
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if err == nil {
		result.BoardID, result.Page, result.FetchedAt = board.ID, page, time.Now()
		if refresh && page == 1 {
			for cachedKey, old := range cache.pages {
				if old.BoardID == board.ID {
					delete(cache.pages, cachedKey)
				}
			}
		}
		if len(cache.pages) >= 128 {
			oldestKey, oldest := "", time.Now()
			for cachedKey, old := range cache.pages {
				if old.FetchedAt.Before(oldest) {
					oldestKey, oldest = cachedKey, old.FetchedAt
				}
			}
			delete(cache.pages, oldestKey)
		}
		cache.pages[key] = cloneRankingPage(result)
		d.writeRankingCacheLocked()
	} else if exists && ctx.Err() == nil && time.Since(cached.FetchedAt) >= 0 && time.Since(cached.FetchedAt) < 24*time.Hour {
		result = cloneRankingPage(cached)
		result.Stale = true
		result.Warning = "站点暂不可用，显示上次取得的榜单，请稍后刷新。"
		err = nil
	}
	pending.page, pending.err = cloneRankingPage(result), err
	delete(cache.pending, key)
	close(pending.done)
	return result, err
}

func (d *Downloader) fetchRankingPage(ctx context.Context, board rankingBoard, page int) (rankingPage, error) {
	switch board.Source {
	case sourceHongguo:
		return d.fetchHongguoRankingPage(ctx, board, page)
	case sourceHuangdou:
		var decoded any
		err := newHuangdouAPIClient(d).call(ctx, "/drama/rank", map[string]any{"tab": board.upstreamKey, "page": strconv.Itoa(page)}, &decoded)
		if err != nil {
			return rankingPage{}, err
		}
		return parseHuangdouRanking(decoded, page)
	case sourceHuangguoAI:
		if page != 1 {
			return rankingPage{}, errors.New("该榜单只有一页")
		}
		base := d.huangguoAIContentBaseURL(ctx)
		pageURL := base + "/ranks/" + board.path + "/"
		body, err := d.fetchProviderText(ctx, pageURL, base+"/")
		if err != nil {
			return rankingPage{}, err
		}
		return parseHuangguoRanking(body, board)
	case sourceHuangju, sourceYeguo, sourceDSD:
		return d.fetchCatalogRankingPage(ctx, board, page)
	case sourceChaoguo:
		if board.path == "" {
			return d.fetchChaoguoRankingPage(ctx, board, page)
		}
		return d.fetchCatalogRankingPage(ctx, board, page)
	default:
		if isDuanjuProviderSource(board.Source) {
			return d.fetchCatalogRankingPage(ctx, board, page)
		}
		return rankingPage{}, fmt.Errorf("不支持的榜单站源 %s", board.Source)
	}
}

func (d *Downloader) fetchCatalogRankingPage(ctx context.Context, board rankingBoard, page int) (rankingPage, error) {
	if singlePageRankingBoard(board) && page != 1 {
		return rankingPage{}, errors.New("该榜单只有一页")
	}
	category := board.path
	if board.Source == sourceYeguo && category == "recommend" {
		category = ""
		categories, err := d.fetchYeguoCategories(ctx)
		if err == nil {
			for _, item := range categories {
				if strings.HasPrefix(item.ID, "recommend:") {
					category = item.ID
					break
				}
			}
		}
	}
	var items []Drama
	var more bool
	var err error
	switch board.Source {
	case sourceHuangju:
		items, more, err = d.fetchHuangjuCatalogPage(ctx, page, category, "")
	case sourceYeguo:
		items, more, err = d.fetchYeguoCatalogPage(ctx, page, category, "")
	case sourceDSD:
		items, more, err = d.fetchDSDCatalogPage(ctx, page, category, "")
	default:
		if isDuanjuProviderSource(board.Source) {
			items, more, err = d.fetchDuanjuCatalogPage(ctx, board.Source, page, category)
		}
	}
	if err != nil {
		return rankingPage{}, err
	}
	if board.Source == sourceDSD {
		more = false
	}
	result := rankingPage{Items: make([]rankingItem, 0, len(items)), HasMore: more}
	for index, drama := range items {
		result.Items = append(result.Items, rankingItem{Rank: (page-1)*20 + index + 1, Drama: rankingDramaWithoutImages(drama)})
	}
	return result, nil
}
