package music

import "fmt"

// StatisticsSource 是可选能力；旧插件和本地来源不必实现统计接口。
type StatisticsSource interface {
	Statistics(period string) (*Statistics, error)
}

// Statistics 是 statistics({period}) 的聚合契约。空 period 请求默认周期。
// 数值用指针区分“平台没有提供”和真实的 0；时长统一为毫秒，不反解析文案。
type Statistics struct {
	Schema            int              `json:"schema"`
	Periods           []string         `json:"periods"`
	Period            string           `json:"period"`
	TotalMs           *int64           `json:"totalMs,omitempty"`
	DailyAverageMs    *int64           `json:"dailyAverageMs,omitempty"`
	Plays             *int64           `json:"plays,omitempty"`
	Songs             *int64           `json:"songs,omitempty"`
	Artists           *int64           `json:"artists,omitempty"`
	ActiveDays        *int64           `json:"activeDays,omitempty"`
	LongestStreakDays *int64           `json:"longestStreakDays,omitempty"`
	PeakHour          *int64           `json:"peakHour,omitempty"`
	Daily             []StatisticsDay  `json:"daily,omitempty"`
	Hourly            []int64          `json:"hourly,omitempty"`
	TopSongs          []StatisticsItem `json:"topSongs,omitempty"`
	TopArtists        []StatisticsItem `json:"topArtists,omitempty"`
}

type StatisticsDay struct {
	Date string `json:"date"`
	Ms   int64  `json:"ms"`
}

type StatisticsItem struct {
	ID     string `json:"id,omitempty"`
	Name   string `json:"name"`
	Artist string `json:"artist,omitempty"`
	Cover  string `json:"cover,omitempty"`
	Plays  *int64 `json:"plays,omitempty"`
	Ms     *int64 `json:"ms,omitempty"`
}

// Validate 拦住协议错误，不能把损坏响应当作“暂无数据”或强制画出缺失模块。
func (s *Statistics) Validate() error {
	if s == nil || s.Schema != 1 || len(s.Periods) == 0 {
		return fmt.Errorf("invalid statistics schema")
	}
	seen := map[string]bool{}
	for _, period := range s.Periods {
		switch period {
		case "today", "week", "month", "year":
		default:
			return fmt.Errorf("invalid statistics period")
		}
		if seen[period] {
			return fmt.Errorf("duplicate statistics period")
		}
		seen[period] = true
	}
	if !seen[s.Period] {
		return fmt.Errorf("statistics period is not supported")
	}
	for _, value := range []*int64{s.TotalMs, s.DailyAverageMs, s.Plays, s.Songs, s.Artists, s.ActiveDays, s.LongestStreakDays, s.PeakHour} {
		if value != nil && *value < 0 {
			return fmt.Errorf("negative statistics value")
		}
	}
	if s.PeakHour != nil && *s.PeakHour > 23 || len(s.Hourly) != 0 && len(s.Hourly) != 24 {
		return fmt.Errorf("invalid statistics hours")
	}
	for _, ms := range s.Hourly {
		if ms < 0 {
			return fmt.Errorf("negative statistics duration")
		}
	}
	for _, day := range s.Daily {
		if day.Ms < 0 {
			return fmt.Errorf("negative statistics duration")
		}
	}
	for _, items := range [][]StatisticsItem{s.TopSongs, s.TopArtists} {
		for _, item := range items {
			if item.Plays != nil && *item.Plays < 0 || item.Ms != nil && *item.Ms < 0 {
				return fmt.Errorf("negative statistics value")
			}
		}
	}
	return nil
}
