package main

import (
	mrand "math/rand/v2"
	"time"
)

// 刷新节奏。小红书没有公开访问限额，这里按「宁慢勿快」取值。
const (
	refreshGapMin   = 15 * time.Second
	refreshGapMax   = 35 * time.Second
	refreshRestMin  = 3 * time.Minute
	refreshRestMax  = 6 * time.Minute
	refreshBatchMin = 15
	refreshBatchMax = 25

	// 每周刷新在凌晨 4 点到 8 点之间停止，避免通宵持续访问。
	refreshQuietStartHour = 4
	refreshQuietEndHour   = 8

	// refreshPageTime 打开并读取一篇笔记的大致耗时，只用于估算。
	refreshPageTime = 5 * time.Second
	// refreshCloseAfter 等待超过此时长就先关闭浏览器。
	refreshCloseAfter = 2 * time.Minute
)

// refreshPacer 决定每条笔记之后等待多久。
type refreshPacer struct {
	untilRest int
}

func (p *refreshPacer) next(failures int) time.Duration {
	if p.untilRest <= 0 {
		p.untilRest = refreshBatchMin + mrand.IntN(refreshBatchMax-refreshBatchMin+1)
	}
	gap := randomDuration(refreshGapMin, refreshGapMax)
	// 失败可能是限流的前兆，每多失败一次间隔加倍。
	gap <<= min(failures, maxRefreshFailures)
	p.untilRest--
	if p.untilRest == 0 {
		gap = max(gap, randomDuration(refreshRestMin, refreshRestMax))
	}
	return gap
}

func randomDuration(low, high time.Duration) time.Duration {
	return low + mrand.N(high-low+1)
}

// quietUntil 处于深夜时返回恢复时间，否则返回零值。
func quietUntil(now time.Time) time.Time {
	if now.Hour() < refreshQuietStartHour || now.Hour() >= refreshQuietEndHour {
		return time.Time{}
	}
	return time.Date(now.Year(), now.Month(), now.Day(), refreshQuietEndHour, 0, 0, 0, now.Location())
}

// refreshFinishAt 估算从 start 开始刷新 count 条的完成时间，已计入凌晨停止的时段。
func refreshFinishAt(start time.Time, count int) time.Time {
	remaining := estimateRefresh(count)
	for {
		if until := quietUntil(start); !until.IsZero() {
			start = until
		}
		stop := time.Date(start.Year(), start.Month(), start.Day(), refreshQuietStartHour, 0, 0, 0, start.Location())
		if !stop.After(start) {
			stop = stop.AddDate(0, 0, 1)
		}
		available := stop.Sub(start)
		if remaining <= available {
			return start.Add(remaining)
		}
		remaining -= available
		start = stop
	}
}

// estimateRefresh 按平均节奏估算刷新 count 条的用时。
func estimateRefresh(count int) time.Duration {
	perNote := refreshPageTime + (refreshGapMin+refreshGapMax)/2 +
		(refreshRestMin+refreshRestMax)/(refreshBatchMin+refreshBatchMax)
	return time.Duration(count) * perNote
}
