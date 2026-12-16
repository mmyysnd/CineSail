package scanner

import (
	"path/filepath"
	"strings"
	"unicode"

	"github.com/mmyysnd/CineSail/internal/media"
)

var languages = map[string]string{}
var isoPairs = `aa aar;ab abk;ae ave;af afr;ak aka;am amh;an arg;ar ara;as asm;av ava;ay aym;az aze;ba bak;be bel;bg bul;bh bih;bi bis;bm bam;bn ben;bo bod tib;br bre;bs bos;ca cat;ce che;ch cha;co cos;cr cre;cs ces cze;cu chu;cv chv;cy cym wel;da dan;de deu ger;dv div;dz dzo;ee ewe;el ell gre;en eng;eo epo;es spa;et est;eu eus baq;fa fas per;ff ful;fi fin;fj fij;fo fao;fr fra fre;fy fry;ga gle;gd gla;gl glg;gn grn;gu guj;gv glv;ha hau;he heb;hi hin;ho hmo;hr hrv;ht hat;hu hun;hy hye arm;hz her;ia ina;id ind;ie ile;ig ibo;ii iii;ik ipk;io ido;is isl ice;it ita;iu iku;ja jpn;jv jav;ka kat geo;kg kon;ki kik;kj kua;kk kaz;kl kal;km khm;kn kan;ko kor;kr kau;ks kas;ku kur;kv kom;kw cor;ky kir;la lat;lb ltz;lg lug;li lim;ln lin;lo lao;lt lit;lu lub;lv lav;mg mlg;mh mah;mi mri mao;mk mkd mac;ml mal;mn mon;mr mar;ms msa may;mt mlt;my mya bur;na nau;nb nob;nd nde;ne nep;ng ndo;nl nld dut;nn nno;no nor;nr nbl;nv nav;ny nya;oc oci;oj oji;om orm;or ori;os oss;pa pan;pi pli;pl pol;ps pus;pt por;qu que;rm roh;rn run;ro ron rum;ru rus;rw kin;sa san;sc srd;sd snd;se sme;sg sag;si sin;sk slk slo;sl slv;sm smo;sn sna;so som;sq sqi alb;sr srp;ss ssw;st sot;su sun;sv swe;sw swa;ta tam;te tel;tg tgk;th tha;ti tir;tk tuk;tl tgl;tn tsn;to ton;tr tur;ts tso;tt tat;tw twi;ty tah;ug uig;uk ukr;ur urd;uz uzb;ve ven;vi vie;vo vol;wa wln;wo wol;xh xho;yi yid;yo yor;za zha;zh zho chi;zu zul`
var isoStandalone = wordSet("ace ach ada ady afa afh ain akk ale alg alt ang anp apa arc arn arp art arw ast ath aus awa bad bai bal ban bas bat bej bem ber bho bik bin bla bnt bra btk bua bug byn cad cai car cau ceb cel chb chg chk chm chn cho chp chr chy cmc cnr cop cpe cpf cpp cus dak dar day del den dgr din doi dra dsb dua dum dyu efi egy eka elx enm ewo fan fat fil fon frm fro frr frs gaa gay gba gem gez gil gmh goh gon gor got grb gsw hai haw hil him hit hmn hsb hup iba ijo ilo inc ine inh ira iro jbo jpr jrb kaa kab kac kam kar kaw kbd kha khi kho kmb kok kos kpe krc krl kro kru kum kut lad lah lam lez lol loz lua lui lun luo lus mad mag mai mak man map mas mdf mdr men mga mic min mkh mnc mni mno moh mos mun mus mwl mwr myn myv nah nai nap nds new nia nic niu nog non nqo nso nub nwc nym nyn nyo nzi osa ota oto paa pag pal pam pap pau peo phi phn pon pra pro raj rap rar roa rom rup sad sah sai sal sam sas sat scn sco sel sem sga sgn shn sid sio sit sla sma smi smj smn sms snk sog son srn srr ssa suk sus sux syc syr tai tem ter tet tig tiv tkl tlh tli tmh tog tpi tsi tum tup tut tvl tyv udm uga umb vai vot wak wal war was wen xal yao yap ypk zap zen znd zun")

func init() {
	for _, row := range strings.Split(isoPairs, ";") {
		codes := strings.Fields(row)
		for _, code := range codes {
			languages[code] = codes[0]
		}
	}
	groups := map[string]string{
		"chs sc gb 简 简体 简中 简体中文 簡 簡體 簡中 簡體中文": "zh-Hans",
		"cht tc big5 繁 繁体 繁體 繁中 繁体中文 繁體中文":    "zh-Hant",
		"en eng english 英 英文": "en", "ja jpn jp 日 日文": "ja", "ko kor kr 韩 韩文": "ko",
		"fr fra fre": "fr", "de deu ger": "de", "es spa": "es", "it ita": "it", "pt por": "pt", "ru rus": "ru", "ar ara": "ar", "th tha": "th", "vi vie": "vi", "nl nld dut": "nl", "sv swe": "sv", "pl pol": "pl", "tr tur": "tr", "id ind": "id", "ms msa may": "ms", "hi hin": "hi", "he heb": "he", "uk ukr": "uk", "cs ces cze": "cs", "el ell gre": "el", "ro ron rum": "ro", "hu hun": "hu", "fi fin": "fi", "da dan": "da", "no nor": "no", "fa fas per": "fa", "bn ben": "bn", "ta tam": "ta", "te tel": "te", "ur urd": "ur", "sr srp": "sr", "hr hrv": "hr", "sk slk slo": "sk", "sl slv": "sl", "bg bul": "bg", "ca cat": "ca", "eu eus baq": "eu", "is isl ice": "is", "af afr": "af", "et est": "et", "lv lav": "lv", "lt lit": "lt", "fil": "fil",
	}
	for aliases, lang := range groups {
		for _, alias := range strings.Fields(aliases) {
			languages[alias] = lang
		}
	}
}

// NormalizeLanguage maps common release aliases to BCP 47.
func NormalizeLanguage(input string) string {
	s := strings.ToLower(strings.TrimSpace(input))
	if isBilingual(s) {
		return "zh-Hans"
	}
	if lang, ok := languages[s]; ok {
		return lang
	}
	if _, variant := media.ParseLanguageTag(s); variant != "" {
		return variant
	}
	if isoStandalone[s] {
		return s
	}
	parts := strings.Split(s, "-")
	if len(parts) > 1 {
		base, ok := languages[parts[0]]
		if !ok {
			return ""
		}
		for i := 1; i < len(parts); i++ {
			part := parts[i]
			for _, r := range part {
				if r > 127 || (!unicode.IsLetter(r) && !unicode.IsDigit(r)) {
					return ""
				}
			}
			switch len(part) {
			case 2:
				parts[i] = strings.ToUpper(part)
			case 4:
				parts[i] = strings.ToUpper(part[:1]) + part[1:]
			case 3:
			default:
				return ""
			}
		}
		parts[0] = base
		return strings.Join(parts, "-")
	}
	return ""
}

var bilingualTags = wordSet("chs&eng chs-eng zh+en 简英 中英 双语")

func isBilingual(s string) bool { return bilingualTags[s] }

// MatchSubtitle checks exact video stems and dot-separated annotation suffixes.
func MatchSubtitle(videoPath, subtitlePath string) (Subtitle, bool) {
	v := stem(videoPath)
	s := stem(subtitlePath)
	if !IsSubtitle(subtitlePath) || len(s) < len(v) || !strings.EqualFold(s[:len(v)], v) || (len(s) > len(v) && s[len(v)] != '.') {
		return Subtitle{}, false
	}
	return parseSubtitle(subtitlePath, strings.TrimPrefix(s[len(v):], ".")), true
}
func parseSubtitle(path, annotations string) Subtitle {
	s := Subtitle{Path: path, Format: ext(path)}
	var title []string
	for _, part := range strings.Split(annotations, ".") {
		if part == "" {
			continue
		}
		p := strings.ToLower(part)
		switch p {
		case "default":
			s.IsDefault = true
		case "forced", "foreign":
			s.IsForced = true
		case "sdh", "cc", "hi":
			s.IsSDH = true
		default:
			if isBilingual(p) {
				s.Language = "zh-Hans"
				title = append(title, "中英双语")
			} else if lang := NormalizeLanguage(p); lang != "" {
				s.Language = lang
			} else {
				title = append(title, part)
			}
		}
	}
	s.Title = strings.Join(title, " ")
	return s
}
func subtitleDirectory(videoDir, subtitleDir string) bool {
	if strings.EqualFold(videoDir, subtitleDir) {
		return true
	}
	if !strings.EqualFold(videoDir, filepath.Dir(subtitleDir)) {
		return false
	}
	switch strings.ToLower(filepath.Base(subtitleDir)) {
	case "subs", "sub", "subtitles", "字幕":
		return true
	}
	return false
}
func associateSubtitles(versions []Version, files []File, singleDedicated bool) {
	for _, f := range files {
		if !IsSubtitle(f.Path) {
			continue
		}
		best := -1
		var matched Subtitle
		for i, v := range versions {
			if !subtitleDirectory(filepath.Dir(v.Path), filepath.Dir(f.Path)) {
				continue
			}
			if sub, ok := MatchSubtitle(v.Path, f.Path); ok && (best < 0 || len(stem(v.Path)) > len(stem(versions[best].Path))) {
				best = i
				matched = sub
			}
		}
		if best < 0 && singleDedicated && len(versions) == 1 && subtitleDirectory(filepath.Dir(versions[0].Path), filepath.Dir(f.Path)) {
			best = 0
			matched = parseSubtitle(f.Path, stem(f.Path))
		}
		if best >= 0 {
			versions[best].Subtitles = append(versions[best].Subtitles, matched)
		}
	}
}
