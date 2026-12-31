package app

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mygo-music/internal/music"
)

// albumCredits 是从专辑原曲目里读出的署名：只认曲目明确给出的艺人与 Credits，
// 不从歌词、标题或专辑名猜测；任何一类没有资料就整类省略。
type albumCredits struct {
	people []albumCredit
}

// albumCredit 是一位参与者和他在本张专辑里的角色。
type albumCredit struct {
	artist music.Artist
	roles  []string
}

// albumCreditRoles 是三类署名的固定顺序和标签，全部复用现有翻译。
func albumCreditRoles() []string { return []string{T("Artists"), T("Songwriters"), T("Producers")} }

// albumCreditsOf 按首次出现的顺序合并同一人的多个角色，重复的署名只留一次。
func albumCreditsOf(tracks []music.Track) albumCredits {
	var out albumCredits
	index := map[string]int{}
	add := func(ar music.Artist, role string) {
		if ar.Name == "" {
			return
		}
		key := ar.ID
		if key == "" {
			key = "name:" + ar.Name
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
	artists, writers, producers := albumCreditRoles()[0], albumCreditRoles()[1], albumCreditRoles()[2]
	for i := range tracks {
		tr := &tracks[i]
		for _, ar := range tr.Artists {
			add(ar, artists)
		}
		if tr.Credits == nil {
			continue
		}
		for _, ar := range tr.Credits.Writers {
			add(ar, writers)
		}
		for _, ar := range tr.Credits.Producers {
			add(ar, producers)
		}
	}
	return out
}

// albumCreditsSection 是曲目之后的署名区块；没有署名时不占位置。
func (a *app) albumCreditsSection(d *albumData) func() {
	credits := albumCreditsOf(d.album.Tracks)
	if len(credits.people) == 0 {
		return nil
	}
	p := a.pal
	return func() {
		ui.Column().Key("album-credits").Style(style.Padding(0, 12, 0, 12), style.Margin(24, 0, 0, 0), style.Gap(14)).Children(func() {
			for _, role := range albumCreditRoles() {
				var people []albumCredit
				for _, person := range credits.people {
					for _, have := range person.roles {
						if have == role {
							people = append(people, person)
							break
						}
					}
				}
				if len(people) == 0 {
					continue
				}
				ui.Column().Key(role).Style(style.Gap(8)).Children(func() {
					ui.Text(role).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(p.muted), style.SingleLine(true))
					// 窄窗换行成多行，不横向溢出，也不挤压上面的曲目。
					ui.Row().Style(style.Wrap(true), style.Gap(8), style.GapY(8)).Children(func() {
						for _, person := range people {
							a.albumCreditChip(person, role)
						}
					})
				})
			}
		})
	}
}

// albumCreditChip 是一位署名者：音源给了头像才画圆形头像，否则只有名字和角色。
func (a *app) albumCreditChip(person albumCredit, role string) {
	p := a.pal
	ar := person.artist
	roles := "· " + strings.Join(person.roles, " / ")
	ui.Row().Key(ar.ID + ar.Name + role).Label(ar.Name + " " + roles).
		Style(style.Align(style.Center), style.Gap(8), style.Height(40), style.Padding(0, 12, 0, 4), style.Radius(20), style.Background(p.hover)).Children(func() {
		if ar.ImageURL != "" {
			ui.Box().Style(style.Width(32), style.Height(32), style.NoShrink(true), style.Radius(999), style.Overflow(style.Clip)).Children(func() {
				a.coverFillWith(ar.ImageURL, 96, 999, iconUser)
			})
		}
		if ar.ID != "" && a.can("artist") {
			link := a.link(ar.Name, p.text, p.muted, route{page: pageArtist, id: ar.ID}, nil)
			a.artistHint(link, a.library, ar)
			link.Style(style.FontSize(13), style.FontWeight(600), style.SingleLine(true), style.MaxWidth(180))
		} else {
			ui.Text(ar.Name).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(p.text), style.SingleLine(true), style.MaxWidth(180))
		}
		ui.Text(roles).Style(style.FontSize(12), style.TextColor(p.muted), style.SingleLine(true))
	})
}
