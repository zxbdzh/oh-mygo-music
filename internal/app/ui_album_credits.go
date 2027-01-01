package app

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// albumCredits 是从专辑原曲目里读出的署名：只认曲目明确给出的艺人与 Credits，
// 不从歌词、标题或专辑名猜测。
type albumCredits struct {
	people []albumCredit
}

// albumCredit 是一位参与者和他在本张专辑里的角色，一人多职只占一行。
type albumCredit struct {
	artist music.Artist
	roles  []string
}

// albumCreditRoles 是三类署名的固定顺序和标签，全部复用现有翻译。
func albumCreditRoles() []string { return []string{T("Artists"), T("Songwriters"), T("Producers")} }

// albumCreditsOf 按首次出现的顺序合并同一人的多个角色，重复的署名只留一次。
// 同名但没有 ID 的人不与有 ID 的合并，键与其它署名处一致。
func albumCreditsOf(tracks []music.Track) albumCredits {
	var out albumCredits
	index := map[string]int{}
	add := func(ar music.Artist, role string) {
		key := artistKey(ar)
		if key == "" {
			return
		}
		at, ok := index[key]
		if !ok {
			at = len(out.people)
			index[key] = at
			out.people = append(out.people, albumCredit{artist: ar})
		}
		for _, have := range out.people[at].roles {
			if have == role {
				return
			}
		}
		out.people[at].roles = append(out.people[at].roles, role)
	}
	roles := albumCreditRoles()
	for i := range tracks {
		tr := &tracks[i]
		for _, ar := range tr.Artists {
			add(ar, roles[0])
		}
		if tr.Credits == nil {
			continue
		}
		for _, ar := range tr.Credits.Writers {
			add(ar, roles[1])
		}
		for _, ar := range tr.Credits.Producers {
			add(ar, roles[2])
		}
	}
	return out
}

// albumCreditsSection 是曲目之后的署名分区：一人一行，名字在上、角色在下，不再用胶囊底。
// 只有演唱没有词曲、制作人等额外资料时整块隐藏：每首曲目已经列出歌手。
func (a *app) albumCreditsSection(d *albumData) func() {
	credits := albumCreditsOf(d.album.Tracks)
	extra := false
	for _, person := range credits.people {
		for _, role := range person.roles {
			if role != albumCreditRoles()[0] {
				extra = true
			}
		}
	}
	if !extra {
		return nil
	}
	return func() {
		ui.Column().Key("album-credits").Style(style.Padding(0, 12, 0, 12), style.Margin(28, 0, 0, 0), style.Gap(12)).Children(func() {
			ui.Text(T("Album credits")).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(a.pal.muted), style.SingleLine(true))
			// 窄窗换行成多列，不横向溢出，也不挤压上面的曲目。
			ui.Row().Style(style.Wrap(true), style.GapX(28), style.GapY(14)).Children(func() {
				for _, person := range credits.people {
					a.albumCreditChip(person)
				}
			})
		})
	}
}

// albumCreditChip 是一位署名者和他在这张专辑里的全部角色；音源给了头像才画圆形头像。
// 层级靠字号和留白区分：名字是正文，角色是次要资料，不加底色。
func (a *app) albumCreditChip(person albumCredit) {
	p := a.pal
	ar := person.artist
	roles := strings.Join(person.roles, " / ")
	ui.Row().Key(artistKey(ar)).Label(ar.Name+" · "+roles).
		Style(style.Align(style.Center), style.Gap(10), style.MinWidth(180), style.MaxWidth(260)).Children(func() {
		if ar.ImageURL != "" {
			ui.Box().Style(style.Width(36), style.Height(36), style.NoShrink(true), style.Radius(999), style.Overflow(style.Clip)).Children(func() {
				a.coverFillWith(ar.ImageURL, 96, 999, iconUser)
			})
		}
		ui.Column().Style(style.Gap(2), style.MinWidth(0)).Children(func() {
			if ar.ID != "" && a.can("artist") {
				link := a.link(ar.Name, p.text, p.muted, route{page: pageArtist, id: ar.ID}, nil)
				a.artistHint(link, a.library, ar)
				link.Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true)).TooltipTruncated()
			} else {
				ui.Text(ar.Name).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(p.text), style.SingleLine(true)).TooltipTruncated()
			}
			ui.Text(roles).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true)).TooltipTruncated()
		})
	})
}
