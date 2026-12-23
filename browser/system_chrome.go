package browser

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/go-rod/rod/lib/proto"
)

// loadSystemIdentity 读取 Chrome 自报的版本与平台信息。
// go-rod 默认给页面套用固定的旧版 UA，且不带 Client Hints，与真实版本不符。
func loadSystemIdentity(b *Browser) (*proto.NetworkSetUserAgentOverride, error) {
	page := b.NewPage()
	defer func() { _ = page.Close() }()
	page = page.Timeout(15 * time.Second)

	// 空 UA 用于撤销 go-rod 的默认覆盖，露出浏览器真实值。
	if err := (proto.NetworkSetUserAgentOverride{}).Call(page); err != nil {
		return nil, err
	}
	// userAgentData 只在安全上下文可用，内部页面无需联网。
	if err := page.Navigate("chrome://version"); err != nil {
		return nil, err
	}
	if err := page.WaitLoad(); err != nil {
		return nil, err
	}
	// Client Hints 只有 JS 接口，go-rod 没有对应能力。
	result, err := page.Eval(`async () => JSON.stringify({
		userAgent: navigator.userAgent,
		metadata: await navigator.userAgentData.getHighEntropyValues(
			["architecture", "bitness", "fullVersionList", "model", "platformVersion", "uaFullVersion"]),
	})`)
	if err != nil {
		return nil, err
	}
	return parseSystemIdentity(result.Value.Str())
}

func parseSystemIdentity(raw string) (*proto.NetworkSetUserAgentOverride, error) {
	var info struct {
		UserAgent string `json:"userAgent"`
		Metadata  struct {
			proto.EmulationUserAgentMetadata
			UAFullVersion string `json:"uaFullVersion"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal([]byte(raw), &info); err != nil {
		return nil, err
	}
	metadata := info.Metadata.EmulationUserAgentMetadata
	if info.UserAgent == "" || metadata.Platform == "" || len(metadata.Brands) == 0 {
		return nil, fmt.Errorf("Chrome 标识信息不完整")
	}
	metadata.FullVersion = info.Metadata.UAFullVersion
	return &proto.NetworkSetUserAgentOverride{
		UserAgent:         strings.Replace(info.UserAgent, "HeadlessChrome/", "Chrome/", 1),
		AcceptLanguage:    acceptLanguage,
		UserAgentMetadata: &metadata,
	}, nil
}
