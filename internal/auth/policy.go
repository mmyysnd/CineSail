package auth

import (
	"encoding/json"
	"github.com/mmyysnd/CineSail/internal/settings"
)

// Policy 是用户和访客共用的播放与分类设置。
type Policy struct {
	Remux          bool            `json:"remux"`
	AudioTranscode bool            `json:"audioTranscode"`
	VideoTranscode bool            `json:"videoTranscode"`
	Proxy          bool            `json:"proxy"`
	MaxBitrateKbps int             `json:"maxBitrateKbps"`
	MaxStreams     int             `json:"maxStreams"`
	Libraries      json.RawMessage `json:"libraries"`
}

// DefaultPolicy 默认只开放重新封装和音频转码。
func DefaultPolicy() Policy {
	return Policy{Remux: true, AudioTranscode: true, Libraries: json.RawMessage(`"all"`)}
}

// AdminPolicy 是管理员的默认播放设置：四种处理方式全部允许、不设上限、可见全部分类。
// 管理员保存着的播放设置可以在后台修改并照样生效；可见分类不随它变，始终是全部。
func AdminPolicy() Policy { p := DefaultPolicy(); p.VideoTranscode = true; p.Proxy = true; return p }

// NormalizePolicy 强制满足转码依赖，保留分类限制并拒绝非法设置。
func NormalizePolicy(p Policy) (Policy, error) {
	if len(p.Libraries) == 0 {
		p.Libraries = json.RawMessage(`"all"`)
	}
	raw, err := settings.Validate("guest.policy", p)
	if err != nil {
		return p, err
	}
	err = json.Unmarshal(raw, &p)
	return p, err
}

// CanSeeLibrary 是所有未来片库查询共用的可见性判断。
func (p Policy) CanSeeLibrary(id int64) bool {
	var all string
	if json.Unmarshal(p.Libraries, &all) == nil {
		return all == "all"
	}
	var ids []int64
	if json.Unmarshal(p.Libraries, &ids) != nil {
		return false
	}
	for _, value := range ids {
		if value == id {
			return true
		}
	}
	return false
}
