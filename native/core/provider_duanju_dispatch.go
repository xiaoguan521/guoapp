package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

func (d *Downloader) fetchDuanjuCategories(ctx context.Context, source string) ([]nativeCategory, error) {
	source = canonicalProviderSource(source)
	if !isDuanjuProviderSource(source) {
		return nil, errors.New("该站源不支持分类读取")
	}
	if source == sourceMaoguo {
		if categories, err := d.fetchMaoguoCategories(ctx); err == nil && len(categories) > 0 {
			return categories, nil
		}
	}
	if static, found := duanjuStaticCategories[source]; found {
		categories := make([]nativeCategory, 0, len(static))
		for _, entry := range static {
			categories = append(categories, nativeCategory{ID: entry.ID, Name: entry.Name})
		}
		return categories, nil
	}
	switch source {
	case sourceYaguo:
		return d.fetchYaguoCategories(ctx)
	case sourceMaoguo:
		return d.fetchMaoguoCategories(ctx)
	}
	return nil, errors.New("该站源暂未提供分类")
}

func (d *Downloader) duanjuCatalogCategories(ctx context.Context, source string) []string {
	categories, err := d.fetchDuanjuCategories(ctx, source)
	if err != nil {
		return nil
	}
	ids := make([]string, 0, len(categories))
	seen := map[string]bool{}
	for _, category := range categories {
		id := strings.TrimSpace(category.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids
}

func (d *Downloader) providerCatalogCategories(ctx context.Context, source string) []string {
	source = canonicalProviderSource(source)
	if !isDuanjuProviderSource(source) || duanjuBrowsesAllInOneFeed(source) {
		return []string{""}
	}
	if source == sourceXingguo {
		return []string{xingguoWalkCategory}
	}
	categories := d.duanjuCatalogCategories(ctx, source)
	if len(categories) == 0 {
		return []string{""}
	}
	return categories
}

func (d *Downloader) fetchDuanjuCatalogPage(ctx context.Context, source string, page int, category string) ([]Drama, bool, error) {
	source = canonicalProviderSource(source)
	// 按站源声明的类型分发，避免新增站源时漏登记分支。
	if spec, found := duanjuSourceSpecFor(source); found && spec.Kind == "maccms" {
		return d.fetchMaccmsCatalogPage(ctx, source, page, category)
	}
	switch source {
	case sourceYaguo:
		return d.fetchYaguoCatalogPage(ctx, page, category)
	case sourceMaoguo:
		return d.fetchMaoguoCatalogPage(ctx, page, category)
	case sourceFanguo:
		return d.fetchFanguoCatalogPage(ctx, page, category)
	case sourceGuanguo:
		return d.fetchGuanguoCatalogPage(ctx, page, category)
	case sourceHeguo:
		return d.fetchHeguoCatalogPage(ctx, page, category)
	case sourceXingguo:
		return d.fetchXingguoCatalogPage(ctx, page, category)
	case sourceHuaguo, sourceWuguo:
		return d.fetchMaccmsCatalogPage(ctx, source, page, category)
	case sourceChaoguo:
		return d.fetchChaoguoCatalogPage(ctx, page, category)
	}
	return nil, false, errors.New("该站源暂未接入目录")
}

func (d *Downloader) fetchDuanjuDetail(ctx context.Context, source, sourceID string) (Drama, []Chapter, error) {
	source = canonicalProviderSource(source)
	if spec, found := duanjuSourceSpecFor(source); found && spec.Kind == "maccms" {
		return d.fetchMaccmsDetail(ctx, source, sourceID)
	}
	switch source {
	case sourceYaguo:
		return d.fetchYaguoDetail(ctx, sourceID)
	case sourceMaoguo:
		return d.fetchMaoguoDetail(ctx, sourceID)
	case sourceFanguo:
		return d.fetchFanguoDetail(ctx, sourceID)
	case sourceGuanguo:
		return d.fetchGuanguoDetail(ctx, sourceID)
	case sourceHeguo:
		return d.fetchHeguoDetail(ctx, sourceID)
	case sourceXingguo:
		return d.fetchXingguoDetail(ctx, sourceID)
	case sourceHuaguo, sourceWuguo:
		return d.fetchMaccmsDetail(ctx, source, sourceID)
	case sourceChaoguo:
		return d.fetchChaoguoDetail(ctx, sourceID)
	}
	return Drama{}, nil, errors.New("该站源暂未接入详情")
}

func (d *Downloader) searchDuanju(ctx context.Context, source, query string) ([]Drama, error) {
	source = canonicalProviderSource(source)
	if spec, found := duanjuSourceSpecFor(source); found && spec.Kind == "maccms" {
		return d.searchMaccms(ctx, source, query)
	}
	switch source {
	case sourceYaguo:
		return d.searchYaguo(ctx, query)
	case sourceMaoguo:
		return d.searchMaoguo(ctx, query)
	case sourceFanguo:
		return d.searchFanguo(ctx, query)
	case sourceGuanguo:
		return d.searchGuanguo(ctx, query)
	case sourceHeguo:
		return d.searchHeguo(ctx, query)
	case sourceXingguo:
		return d.searchXingguo(ctx, query)
	case sourceHuaguo, sourceWuguo:
		return d.searchMaccms(ctx, source, query)
	case sourceChaoguo:
		items, _, err := d.searchChaoguoPage(ctx, query, 1)
		return items, err
	}
	return nil, errors.New("该站源不支持在线搜索")
}

func (d *Downloader) searchDuanjuPage(ctx context.Context, source, query string, page int) ([]Drama, bool, error) {
	source = canonicalProviderSource(source)
	if source == sourceChaoguo {
		if page < 1 {
			page = 1
		}
		return d.searchChaoguoPage(ctx, query, page)
	}
	items, err := d.searchDuanju(ctx, source, query)
	return items, false, err
}

func duanjuSupportsSearch(source string) bool {
	spec, found := duanjuSourceSpecFor(source)
	return found && spec.Searcher
}

func duanjuSourceIsSingle(source string) bool {
	spec, found := duanjuSourceSpecFor(source)
	return found && spec.Single
}

func duanjuSupportsPaging(source string) bool {
	spec, found := duanjuSourceSpecFor(source)
	return found && spec.Paged
}

func duanjuBrowsesAllInOneFeed(source string) bool {
	spec, found := duanjuSourceSpecFor(source)
	return found && spec.BrowseAll
}

func (d *Downloader) resolveDuanjuMedia(ctx context.Context, task Task) (providerMedia, error) {
	source := canonicalProviderSource(task.Chapter.Source)
	name := duanjuSourceName(source)
	switch source {
	case sourceHeguo:
		return d.resolveHeguoMedia(ctx, task)
	}
	base := d.duanjuBaseURL(source)
	if base == "" {
		return providerMedia{}, errors.New("站源地址不可用")
	}
	address := strings.TrimSpace(task.Chapter.VideoURL)
	pageURL := strings.TrimSpace(task.Chapter.PageURL)
	referer := firstNonEmpty(task.Chapter.Referer, base+"/")
	// 网页型站源的分集保存在详情页，需要即时解析真实播放地址。
	if !isProviderHTTPMediaURL(address) || !duanjuLooksLikeMedia(address) {
		if pageURL == "" {
			if source, sourceID, valid := splitProviderDramaID(task.DramaID); valid {
				if _, chapters, err := d.fetchDuanjuDetail(ctx, source, sourceID); err == nil {
					for _, fresh := range chapters {
						if fresh.ID == task.Chapter.ID {
							address = fresh.VideoURL
							pageURL = fresh.PageURL
							break
						}
					}
				}
			}
		}
		if pageURL != "" {
			resolved, err := d.resolveDuanjuWebPage(ctx, source, pageURL, referer)
			if err != nil {
				return providerMedia{}, err
			}
			return d.prepareWebProviderMedia(ctx, resolved, name)
		}
	}
	if !isProviderHTTPMediaURL(address) {
		return providerMedia{}, fmt.Errorf("%s未返回有效播放地址，请刷新章节后重试", name)
	}
	return d.prepareWebProviderMedia(ctx, providerMedia{URL: address, Referer: referer}, name)
}

func duanjuLooksLikeMedia(address string) bool {
	lower := strings.ToLower(address)
	return strings.Contains(lower, ".m3u8") || strings.Contains(lower, ".mp4") || strings.Contains(lower, ".flv")
}

func (d *Downloader) resolveDuanjuWebPage(ctx context.Context, source, pageURL, referer string) (providerMedia, error) {
	body, err := d.fetchProviderText(ctx, pageURL, referer)
	if err != nil {
		return providerMedia{}, err
	}
	address := maccmsNormalizePlaybackURL(maccmsPlayerURL(body))
	// 部分站点的播放数据指向一个播放器包装页而不是媒体地址（例如 hsckyun 的
	// share 页），需要再取一层才能拿到真正的清单。限制为两跳，避免在异常
	// 页面上反复跟随。
	for hop := 0; hop < 2 && address != ""; hop++ {
		if duanjuLooksLikeMedia(address) || !isProviderHTTPMediaURL(address) {
			break
		}
		nested, err := d.fetchProviderText(ctx, address, firstNonEmpty(referer, pageURL))
		if err != nil {
			break
		}
		next := maccmsNormalizePlaybackURL(maccmsPlayerURL(nested))
		if next == "" || next == address {
			break
		}
		address = next
	}
	if address == "" {
		return providerMedia{}, fmt.Errorf("%s未返回有效播放地址，请刷新章节后重试", duanjuSourceName(source))
	}
	return providerMedia{URL: address, Referer: pageURL}, nil
}

func (d *Downloader) duanjuSourceProbe(ctx context.Context, source string) (string, error) {
	source = canonicalProviderSource(source)
	items, _, err := d.fetchDuanjuCatalogPage(ctx, source, 1, "")
	if err != nil {
		return "", err
	}
	if len(items) == 0 {
		return "", errors.New("站源入口可达，但没有解析到有效剧集")
	}
	return fmt.Sprintf("已解析 %d 部剧", len(items)), nil
}

func duanjuFirstCategory(source string) string {
	if static, found := duanjuStaticCategories[canonicalProviderSource(source)]; found && len(static) > 0 {
		return static[0].ID
	}
	return ""
}
