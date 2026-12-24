package mpcore

import "strings"

// DefaultReleaseGroups returns the built-in public release-group / fansub regex baseline
// aligned with MoviePilot v3 ReleaseGroupsMatcher so common PT/P2P/anime groups (e.g. NTb,
// CMCTV, WiKi, FRDS, FLUX, ADWeb, HHWEB) are recognized out of the box without manual config.
func DefaultReleaseGroups() []string {
	return []string{
		`FF(?:(?:A|WE)B|CD|E(?:DU|B)|TV)`,
		`Audies`, `AD(?:Audio|E(?:book|)|Music|Web)`,
		`BeiTai`,
		`Bts(?:CHOOL|HD|PAD|TV)`, `Zone`,
		`CarPT`,
		`CHD(?:Bits|PAD|(?:|HK)TV|WEB|)`, `StBOX`, `OneHD`, `Lee`, `xiaopie`,
		`(?:(?:iNT|(?:HALFC|Mini(?:S|H|FH)D))-|)TLF`,
		`(?:DG|GBWE)B`,
		`Hares(?:(?:M|T)V|Web|)`,
		`HDA(?:pad|rea|TV)`, `EPiC`,
		`HDC(?:hina|TV|)`, `k9611`, `tudou`, `iHD`,
		`D(?:ream|BTV)`, `(?:HD|QHstudI)o`,
		`beAst(?:TV|)`,
		`HDH(?:ome|Pad|TV|WEB|)`,
		`HDPT(?:Web|)`,
		`HDS(?:ky|TV|Pad|WEB|)`, `AQLJ`,
		`HDZ(?:one|)`,
		`HHWEB`,
		`HTPT`,
		`FRDS`, `Yumi`, `cXcY`,
		`L(?:eague(?:(?:C|H)D|(?:M|T)V|NF|WEB)|HD)`, `i18n`, `CiNT`,
		`MTeam(?:TV|)`, `MPAD`, `MWeb`,
		`Our(?:Bits|TV)`, `FLTTH`, `Ao`, `PbK`, `MGs`, `iLove(?:HD|TV)`,
		`Panda`, `AilMWeb`,
		`PiGo(?:NF|(?:H|WE)B)`,
		`PTer(?:DIY|Game|(?:M|T)V|WEB|)`,
		`PTH(?:Audio|eBook|music|ome|tv|WEB|)`,
		`PTsbao`, `OPS`, `F(?:Fans(?:AIeNcE|BD|D(?:VD|IY)|TV|WEB)|HDMv)`, `SGXT`,
		`PuTao`,
		`CMCT(?:V|)`,
		`Shark(?:WEB|DIY|TV|MV|)`,
		`TJUPT`,
		`TTG`, `WiKi`, `NGB`, `DoA`, `(?:ARi|ExRE)N`,
		`B(?:MDru|eyondHD|TN)`, `C(?:fandora|trlhd|MRG)`, `DON`, `EVO`, `FLUX`, `HONE(?:yG|)`,
		`N(?:oGroup|T(?:b|G))`, `PandaMoon`, `SMURF`, `T(?:EPES|aengoo|rollHD)`,
		`ANi`, `HYSUB`, `KTXP`, `LoliHouse`, `MCE`, `Nekomoe kissaten`, `SweetSub`, `MingY`,
		`(?:Lilith|NC)-Raws`, `织梦字幕组`, `枫叶字幕组`, `猎户手抄部`, `喵萌奶茶屋`, `漫猫字幕社`,
		`霜庭云花Sub`, `北宇治字幕组`, `氢气烤肉架`, `云歌字幕组`, `萌樱字幕组`, `极影字幕社`,
		`悠哈璃羽字幕社`, `❀拨雪寻春❀`, `沸羊羊(?:制作|字幕组)`, `(?:桜|樱)都字幕组`,
		`FROG(?:E|Web|)`,
		`UB(?:its|WEB|TV)`,
	}
}

// BuildEffectiveReleaseGroups merges built-in default release groups with user CustomReleaseGroups
// into a single pipe-separated regex pattern for mpcore WASM ParseOptions.
func BuildEffectiveReleaseGroups(custom []string) string {
	defaults := DefaultReleaseGroups()
	out := make([]string, 0, len(defaults)+len(custom))
	seen := make(map[string]bool, len(defaults)+len(custom))
	for _, g := range defaults {
		if t := strings.TrimSpace(g); t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	for _, g := range custom {
		if t := strings.TrimSpace(g); t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return strings.Join(out, "|")
}
