package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// 演示片库的图片全部由 FFmpeg 的表达式逐像素算出来：渐变的天空、山脊、海面、城市轮廓、
// 星空……不下载、不复制任何现成图片。同一组参数永远得到同一张图。
//
// 表达式里的坐标：X/H 是以画面高度为单位的横坐标，Y/H 是纵坐标（0 在顶部），
// 这样同一个场景可以同时画成竖版海报和横版背景图。

type rgb [3]float64

// layer 是盖在画面上的一层颜色；alpha 是 0–1 的表达式，to 不为空时颜色自上而下渐变。
type layer struct {
	color rgb
	to    *rgb
	alpha string
}

type scene struct {
	top, bottom rgb
	curve       float64 // 天空渐变的弯曲程度，1 为均匀
	layers      []layer
}

func num(v float64) string { return strconv.FormatFloat(v, 'f', 4, 64) }

func hsl(h, s, l float64) rgb {
	h = math.Mod(math.Mod(h, 360)+360, 360) / 360
	channel := func(t float64) float64 {
		t = math.Mod(t+1, 1)
		q := l + s - l*s
		if l < 0.5 {
			q = l * (1 + s)
		}
		p := 2*l - q
		switch {
		case t < 1.0/6:
			return p + (q-p)*6*t
		case t < 0.5:
			return q
		case t < 2.0/3:
			return p + (q-p)*(2.0/3-t)*6
		}
		return p
	}
	return rgb{255 * channel(h+1.0/3), 255 * channel(h), 255 * channel(h-1.0/3)}
}

func mix(a, b rgb, t float64) rgb {
	return rgb{a[0] + (b[0]-a[0])*t, a[1] + (b[1]-a[1])*t, a[2] + (b[2]-a[2])*t}
}

// rnd 由种子得到一串稳定的 0–1 数字，决定山脊的起伏、楼的高矮这些细节。
type rnd struct{ state uint64 }

func newRnd(seed int) *rnd { return &rnd{state: uint64(seed)*0x9E3779B97F4A7C15 + 0x1234567} }
func (r *rnd) next() float64 {
	r.state ^= r.state << 13
	r.state ^= r.state >> 7
	r.state ^= r.state << 17
	return float64(r.state>>11) / float64(1<<53)
}
func (r *rnd) between(a, b float64) float64 { return a + (b-a)*r.next() }

const (
	px = "(X/H)" // 以高度为单位的横坐标
	py = "(Y/H)"
)

func scale(alpha string, k float64) string { return "(" + num(k) + "*" + alpha + ")" }
func times(a, b string) string             { return "(" + a + "*" + b + ")" }

// disc：圆心在横向 u、纵向 v 处，半径 r（高度的倍数）的圆，边缘有 soft 宽的过渡。
func disc(u, v, r, soft float64) string {
	return fmt.Sprintf("clip((%s-hypot(%s-%s*W/H,%s-%s))/%s,0,1)", num(r), px, num(u), py, num(v), num(soft))
}

// glow：同一位置向外衰减的光晕。
func glow(u, v, r float64) string {
	return fmt.Sprintf("exp(-(pow(%s-%s*W/H,2)+pow(%s-%s,2))/%s)", px, num(u), py, num(v), num(r*r))
}

// below：纵向 v 以下为 1。
func below(v, soft float64) string {
	return fmt.Sprintf("clip((%s-%s)/%s,0,1)", py, num(v), num(soft))
}

// ridge：一条起伏的轮廓线以下为 1。
func ridge(r *rnd, base, amp, freq, soft float64) string {
	line := num(base)
	for i := 0; i < 3; i++ {
		k := math.Pow(2.1, float64(i))
		line += fmt.Sprintf("+%s*sin(%s*%s+%s)", num(amp/k), num(freq*k*r.between(0.8, 1.25)), px, num(r.between(0, 6.283)))
	}
	return fmt.Sprintf("clip((%s-(%s))/%s,0,1)", py, line, num(soft))
}

// noise：按格子取的稳定随机数，格子边长为高度的 1/cells。
func noise(cellsX, cellsY float64, seed float64) string {
	return fmt.Sprintf("abs(mod(sin(floor(%s*%s)*12.9898+floor(%s*%s)*78.233+%s)*43758.5453,1))", px, num(cellsX), py, num(cellsY), num(seed))
}

// stars：稀疏的亮点，越靠近地平线越少。
func stars(seed, horizon float64) string {
	return fmt.Sprintf("(gt(abs(mod(sin(X*12.9898+Y*78.233+%s)*43758.5453,1)),0.9982)*clip((%s-%s)/0.25,0,1))", num(seed), num(horizon), py)
}

func (s scene) channel(c int) string {
	curve := s.curve
	if curve == 0 {
		curve = 1
	}
	e := fmt.Sprintf("lerp(%s,%s,pow(%s,%s))", num(s.top[c]), num(s.bottom[c]), py, num(curve))
	for _, l := range s.layers {
		color := num(l.color[c])
		if l.to != nil {
			color = fmt.Sprintf("lerp(%s,%s,%s)", num(l.color[c]), num(l.to[c]), py)
		}
		e = "lerp(" + e + "," + color + "," + l.alpha + ")"
	}
	return e
}

// filter 返回把一张纯色画布画成这个场景的滤镜串。
func (s scene) filter() string {
	return "format=gbrp,geq=r='" + s.channel(0) + "':g='" + s.channel(1) + "':b='" + s.channel(2) + "'"
}

// 场景名到画法；hue 决定主色，seed 决定细节。
var scenes = map[string]func(hue float64, seed int) scene{
	"ridges": sceneRidges, "sea": sceneSea, "city": sceneCity, "orbit": sceneOrbit, "dunes": sceneDunes,
	"forest": sceneForest, "aurora": sceneAurora, "beams": sceneBeams, "rings": sceneRings, "bokeh": sceneBokeh,
	"fields": sceneFields, "snow": sceneSnow,
}

// 黄昏的群山：太阳、光晕、三层由浅到深的山脊。
func sceneRidges(hue float64, seed int) scene {
	r := newRnd(seed)
	warm := hsl(hue+r.between(-12, 12), 0.72, 0.62)
	s := scene{top: hsl(hue+200, 0.45, 0.16), bottom: warm, curve: 1.5}
	u, v := r.between(0.28, 0.72), r.between(0.36, 0.46)
	s.layers = append(s.layers,
		layer{color: hsl(hue+18, 0.95, 0.78), alpha: scale(glow(u, v, 0.34), 0.55)},
		layer{color: hsl(hue+30, 1, 0.9), alpha: disc(u, v, r.between(0.05, 0.075), 0.004)},
	)
	for i := 0; i < 3; i++ {
		t := float64(i) / 2
		shade := mix(hsl(hue+215, 0.34, 0.3), hsl(hue+230, 0.4, 0.07), t)
		s.layers = append(s.layers, layer{color: shade, alpha: ridge(r, 0.56+0.13*float64(i), 0.05-0.008*float64(i), r.between(2.2, 3.4)+float64(i), 0.004)})
	}
	return s
}

// 海上日落：低垂的太阳、海平线、水面上一道道反光。
func sceneSea(hue float64, seed int) scene {
	r := newRnd(seed)
	s := scene{top: hsl(hue+205, 0.5, 0.2), bottom: hsl(hue+8, 0.8, 0.66), curve: 2.2}
	u, horizon := r.between(0.3, 0.7), r.between(0.56, 0.64)
	sun := hsl(hue+26, 1, 0.86)
	deep, shallow := hsl(hue+212, 0.5, 0.08), hsl(hue+200, 0.42, 0.26)
	ripple := fmt.Sprintf("(pow(0.5+0.5*sin(%s*%s+6*sin(%s*7)),6)*exp(-pow((%s-%s*W/H)/(0.05+0.5*(%s-%s)),2)))", py, num(r.between(210, 260)), px, px, num(u), py, num(horizon))
	s.layers = append(s.layers,
		layer{color: sun, alpha: scale(glow(u, horizon-0.05, 0.3), 0.6)},
		layer{color: sun, alpha: disc(u, horizon-0.045, 0.07, 0.004)},
		layer{color: shallow, to: &deep, alpha: below(horizon, 0.003)},
		layer{color: sun, alpha: times(below(horizon, 0.003), scale(ripple, 0.8))},
	)
	if r.next() > 0.4 { // 一叶帆影
		x, w := r.between(0.2, 0.8), 0.022
		sail := fmt.Sprintf("(lt(abs(%s-%s*W/H),%s*(1-(%s-%s)/0.11))*between(%s,%s,%s))", px, num(x), num(w), num(horizon), py, py, num(horizon-0.11), num(horizon+0.004))
		s.layers = append(s.layers, layer{color: hsl(hue+220, 0.4, 0.05), alpha: sail})
	}
	return s
}

// 夜晚的城市：月亮、两排高低错落的楼、亮着灯的窗。
func sceneCity(hue float64, seed int) scene {
	r := newRnd(seed)
	s := scene{top: hsl(hue+230, 0.55, 0.07), bottom: hsl(hue+300, 0.5, 0.3), curve: 1.3}
	s.layers = append(s.layers,
		layer{color: hsl(hue+20, 0.9, 0.6), alpha: scale(below(0.5, 0.5), 0.35)},
		layer{color: rgb{255, 255, 255}, alpha: stars(r.between(0, 50), 0.6)},
		layer{color: hsl(hue+50, 0.3, 0.92), alpha: disc(r.between(0.2, 0.8), r.between(0.14, 0.24), 0.045, 0.004)},
	)
	for i := 0; i < 2; i++ {
		n, k := 7.0+5*float64(i), r.between(1, 90)
		height := fmt.Sprintf("(%s+%s*abs(mod(sin(floor(%s*%s)*127.1+%s)*43758.5453,1)))", num(0.2+0.06*float64(i)), num(0.34-0.1*float64(i)), px, num(n), num(k))
		inside := fmt.Sprintf("gt(%s,1-%s)", py, height)
		tone := mix(hsl(hue+240, 0.4, 0.16), hsl(hue+240, 0.45, 0.05), float64(i))
		s.layers = append(s.layers, layer{color: tone, alpha: inside})
		cols, rows := n*5, 34.0
		lit := fmt.Sprintf("(%s*gt(%s,%s)*lt(mod(%s*%s,1),0.55)*lt(mod(%s*%s,1),0.5)*gt(%s,1-%s+0.012))", inside, noise(cols, rows, k), num(0.68-0.1*float64(i)), px, num(cols), py, num(rows), py, height)
		s.layers = append(s.layers, layer{color: hsl(hue+40, 0.95, 0.72), alpha: scale(lit, 0.9)})
	}
	return s
}

// 轨道上：星空、一颗占了半个画面的行星和它边缘的辉光。
func sceneOrbit(hue float64, seed int) scene {
	r := newRnd(seed)
	s := scene{top: hsl(hue+240, 0.5, 0.03), bottom: hsl(hue+220, 0.6, 0.12), curve: 1}
	u, v, radius := r.between(0.25, 0.75), r.between(1.15, 1.35), r.between(0.72, 0.86)
	s.layers = append(s.layers,
		layer{color: hsl(hue+280, 0.7, 0.4), alpha: scale(glow(r.between(0.1, 0.9), r.between(0.1, 0.4), 0.45), 0.4)},
		layer{color: rgb{255, 255, 255}, alpha: stars(r.between(0, 50), 1.2)},
		layer{color: hsl(hue+190, 0.9, 0.72), alpha: scale(glow(u, v, radius+0.05), 0.75)},
		layer{color: hsl(hue+205, 0.6, 0.22), to: ptr(hsl(hue+215, 0.6, 0.05)), alpha: disc(u, v, radius, 0.004)},
		layer{color: hsl(hue+185, 0.9, 0.8), alpha: times(disc(u, v, radius, 0.004), fmt.Sprintf("clip(1-(%s-hypot(%s-%s*W/H,%s-%s))/0.035,0,1)", num(radius), px, num(u), py, num(v)))},
		layer{color: hsl(hue+40, 0.5, 0.82), alpha: disc(r.between(0.15, 0.85), r.between(0.14, 0.3), r.between(0.018, 0.034), 0.003)},
	)
	return s
}

// 沙丘：大而圆的太阳、平缓的沙脊。
func sceneDunes(hue float64, seed int) scene {
	r := newRnd(seed)
	s := scene{top: hsl(hue+12, 0.7, 0.42), bottom: hsl(hue+36, 0.9, 0.74), curve: 0.9}
	u := r.between(0.3, 0.7)
	s.layers = append(s.layers, layer{color: hsl(hue+44, 1, 0.9), alpha: disc(u, r.between(0.36, 0.44), r.between(0.13, 0.17), 0.006)})
	for i := 0; i < 4; i++ {
		t := float64(i) / 3
		s.layers = append(s.layers, layer{color: mix(hsl(hue+22, 0.75, 0.5), hsl(hue+352, 0.55, 0.12), t), alpha: ridge(r, 0.52+0.12*float64(i), 0.045, r.between(1.1, 1.8), 0.004)})
	}
	return s
}

// 雾中的树林：远近三排树干，越近越深。
func sceneForest(hue float64, seed int) scene {
	r := newRnd(seed)
	s := scene{top: hsl(hue+150, 0.32, 0.6), bottom: hsl(hue+165, 0.3, 0.3), curve: 1}
	s.layers = append(s.layers, layer{color: hsl(hue+70, 0.7, 0.86), alpha: scale(glow(r.between(0.3, 0.7), 0.25, 0.4), 0.6)})
	for i := 0; i < 3; i++ {
		t := float64(i) / 2
		freq, width := 34.0-10*float64(i), 0.97-0.03*float64(i)
		trunk := fmt.Sprintf("gt(abs(sin(%s*%s+%s+0.12*sin(%s*3+%s))),%s)", px, num(freq), num(r.between(0, 6)), py, num(r.between(0, 6)), num(width))
		s.layers = append(s.layers, layer{color: mix(hsl(hue+160, 0.3, 0.4), hsl(hue+175, 0.4, 0.06), t), alpha: trunk})
		s.layers = append(s.layers, layer{color: mix(hsl(hue+160, 0.3, 0.38), hsl(hue+175, 0.4, 0.05), t), alpha: ridge(r, 0.8+0.07*float64(i), 0.02, 5, 0.004)})
	}
	return s
}

// 极光：夜空里一道道垂落的光幕，下面是雪地的轮廓。
func sceneAurora(hue float64, seed int) scene {
	r := newRnd(seed)
	s := scene{top: hsl(hue+235, 0.6, 0.05), bottom: hsl(hue+215, 0.55, 0.16), curve: 1}
	s.layers = append(s.layers, layer{color: rgb{255, 255, 255}, alpha: stars(r.between(0, 50), 0.75)})
	for i := 0; i < 2; i++ {
		centre := fmt.Sprintf("(%s+%s*sin(%s*%s+%s))", num(0.3+0.12*float64(i)), num(0.09), px, num(r.between(2, 3.6)), num(r.between(0, 6)))
		curtain := fmt.Sprintf("(exp(-pow((%s-%s)/%s,2))*(0.55+0.45*sin(%s*%s+%s)))", py, centre, num(0.11+0.04*float64(i)), px, num(r.between(26, 44)), num(r.between(0, 6)))
		s.layers = append(s.layers, layer{color: hsl(hue+150+90*float64(i), 0.85, 0.6), alpha: scale(curtain, 0.75-0.2*float64(i))})
	}
	s.layers = append(s.layers,
		layer{color: hsl(hue+215, 0.3, 0.2), alpha: ridge(r, 0.74, 0.05, 2.6, 0.004)},
		layer{color: hsl(hue+220, 0.4, 0.07), alpha: ridge(r, 0.86, 0.03, 4, 0.004)},
	)
	return s
}

// 舞台：从顶上打下来的几束光。
func sceneBeams(hue float64, seed int) scene {
	r := newRnd(seed)
	s := scene{top: hsl(hue+250, 0.6, 0.1), bottom: hsl(hue+280, 0.55, 0.05), curve: 1}
	for i := 0; i < 4; i++ {
		u, lean, spread := r.between(0.1, 0.9), r.between(-0.5, 0.5), r.between(0.05, 0.11)
		beam := fmt.Sprintf("(exp(-pow((%s-%s*W/H-%s*%s)/(0.012+%s*%s),2))*(1-0.75*%s))", px, num(u), num(lean), py, num(spread), py, py)
		s.layers = append(s.layers, layer{color: hsl(hue+float64(i)*38, 0.9, 0.68), alpha: scale(beam, 0.6)})
	}
	crowd := fmt.Sprintf("clip((%s-(0.86+0.02*abs(sin(%s*31))+0.012*sin(%s*83)))/0.004,0,1)", py, px, px)
	s.layers = append(s.layers, layer{color: hsl(hue+260, 0.5, 0.03), alpha: crowd})
	return s
}

// 同心圆：一圈圈向外荡开的色带。
func sceneRings(hue float64, seed int) scene {
	r := newRnd(seed)
	s := scene{top: hsl(hue+340, 0.6, 0.3), bottom: hsl(hue+20, 0.75, 0.55), curve: 1}
	u, v := r.between(0.3, 0.7), r.between(0.35, 0.6)
	for i := 0; i < 5; i++ {
		t := float64(i) / 4
		s.layers = append(s.layers, layer{color: mix(hsl(hue+350, 0.7, 0.42), hsl(hue+48, 0.95, 0.8), t), alpha: disc(u, v, 0.62-0.125*float64(i), 0.004)})
	}
	s.layers = append(s.layers, layer{color: hsl(hue+225, 0.45, 0.1), alpha: ridge(r, 0.8, 0.03, 2.2, 0.004)})
	return s
}

// 夜雨里的灯：一粒粒大小不一的失焦光斑。
func sceneBokeh(hue float64, seed int) scene {
	r := newRnd(seed)
	s := scene{top: hsl(hue+225, 0.5, 0.08), bottom: hsl(hue+255, 0.5, 0.16), curve: 1}
	for i := 0; i < 14; i++ {
		radius := r.between(0.03, 0.1)
		tone := hsl(hue+r.between(-30, 70), 0.9, r.between(0.55, 0.72))
		u, v := r.between(0.02, 0.98), r.between(0.08, 0.92)
		s.layers = append(s.layers, layer{color: tone, alpha: scale(disc(u, v, radius, 0.012), r.between(0.22, 0.5))})
	}
	return s
}

// 田野：一垄垄伸向远处的地、一棵树。
func sceneFields(hue float64, seed int) scene {
	r := newRnd(seed)
	s := scene{top: hsl(hue+195, 0.6, 0.62), bottom: hsl(hue+50, 0.75, 0.84), curve: 1.4}
	horizon, vanish := r.between(0.5, 0.58), r.between(0.3, 0.7)
	rows := fmt.Sprintf("(%s*(0.5+0.5*sin((%s-%s*W/H)/(%s-%s+0.02)*%s)))", below(horizon, 0.003), px, num(vanish), py, num(horizon), num(r.between(9, 14)))
	u := r.between(0.2, 0.8)
	s.layers = append(s.layers,
		layer{color: hsl(hue+60, 1, 0.94), alpha: disc(r.between(0.2, 0.8), r.between(0.16, 0.28), 0.05, 0.005)},
		layer{color: hsl(hue+95, 0.42, 0.34), alpha: ridge(r, horizon-0.04, 0.025, 1.6, 0.004)},
		layer{color: hsl(hue+62, 0.62, 0.5), to: ptr(hsl(hue+40, 0.6, 0.32)), alpha: below(horizon, 0.003)},
		layer{color: hsl(hue+48, 0.6, 0.3), alpha: scale(rows, 0.45)},
		layer{color: hsl(hue+110, 0.4, 0.14), alpha: disc(u, horizon-0.085, 0.06, 0.006)},
		layer{color: hsl(hue+110, 0.4, 0.12), alpha: fmt.Sprintf("(lt(abs(%s-%s*W/H),0.006)*between(%s,%s,%s))", px, num(u), py, num(horizon-0.06), num(horizon+0.03))},
	)
	return s
}

// 雪山：冷色的天、覆雪的尖峰。
func sceneSnow(hue float64, seed int) scene {
	r := newRnd(seed)
	s := scene{top: hsl(hue+212, 0.55, 0.34), bottom: hsl(hue+195, 0.5, 0.82), curve: 1.2}
	peak := func(u, top, width float64) string {
		return fmt.Sprintf("clip((%s-(%s+abs(%s-%s*W/H)/%s+0.012*sin(%s*40)))/0.004,0,1)", py, num(top), px, num(u), num(width), px)
	}
	for i := 0; i < 3; i++ {
		u, top, width := r.between(0.12, 0.88), r.between(0.2, 0.36)+0.07*float64(i), r.between(0.9, 1.5)
		rock := mix(hsl(hue+215, 0.3, 0.46), hsl(hue+222, 0.38, 0.2), float64(i)/2)
		s.layers = append(s.layers,
			layer{color: rock, alpha: peak(u, top, width)},
			layer{color: hsl(hue+200, 0.4, 0.95), alpha: times(peak(u, top, width), fmt.Sprintf("clip((%s+0.1+0.03*sin(%s*23)-%s)/0.004,0,1)", num(top), px, py))},
		)
	}
	s.layers = append(s.layers, layer{color: hsl(hue+218, 0.42, 0.11), alpha: ridge(r, 0.82, 0.03, 3, 0.004)})
	return s
}

func ptr(c rgb) *rgb { return &c }

// portrait：演员头像——纯色背景上的一个剪影，只为了让界面有图可放。
func portrait(hue float64, seed int) scene {
	r := newRnd(seed)
	s := scene{top: hsl(hue, 0.5, 0.6), bottom: hsl(hue+30, 0.55, 0.36), curve: 1}
	shade := hsl(hue+200, 0.35, 0.16)
	v := r.between(0.38, 0.42)
	s.layers = append(s.layers,
		layer{color: hsl(hue+40, 0.8, 0.8), alpha: scale(glow(r.between(0.2, 0.8), 0.2, 0.5), 0.5)},
		layer{color: shade, alpha: disc(0.5, v, 0.17, 0.006)},
		layer{color: shade, alpha: fmt.Sprintf("clip((0.4-hypot((%s-0.5*W/H)*0.82,(%s-1.04)*1.05))/0.006,0,1)", px, py)},
	)
	return s
}

// escapeFilterPath 让一个文件路径可以写进滤镜参数（Windows 盘符里的冒号要转义）。
func escapeFilterPath(path string) string {
	return strings.ReplaceAll(strings.ReplaceAll(path, `\`, "/"), ":", `\:`)
}
