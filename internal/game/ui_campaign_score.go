package game

import (
	"fmt"
	"image/color"
	"math"
	"strconv"

	"github.com/hajimehoshi/ebiten/v2"
	uitext "ugataima/assets/text"
	"ugataima/internal/config"
	"ugataima/internal/highscore"
	"ugataima/internal/monster"
)

// Both the live tally and the selected record use these columns and totals.
type scoreLine struct {
	name, detail string
	points       int
}

type scoreLines [6]scoreLine

func scoreNumber(n int) string { return groupedInt(int64(n)) }
func scoreRows(e highscore.Entry) scoreLines {
	p, v := e.Parts(), e.Earnings
	q, b := strconv.Itoa(v.Quests), strconv.Itoa(v.Bosses)
	if v.Estimated && e.OriginalScore > 0 {
		q = uitext.Text("ui.score_missing")
		b = q
	}
	return scoreLines{
		{uitext.Text("ui.score_xp"), scoreNumber(v.FirstXP+v.RepeatXP) + " XP", p.Experience},
		{uitext.Text("ui.score_gold"), scoreNumber(v.Gold), p.Gold},
		{uitext.Text("ui.score_quests"), q, p.Quests},
		{uitext.Text("ui.score_bosses"), b, p.Bosses},
		{uitext.Text("ui.score_time"), e.PlayTime, p.Speed},
		{uitext.Text("ui.difficulty"), fmt.Sprintf("%s x%d.%02d", e.Difficulty.Name(), p.Percent/100, p.Percent%100), p.Total() - p.Base()},
	}
}

var highScorePartTones = [...]color.RGBA{
	buildsBarTones.primary[2], rarityGold, buildsBarTones.primary[0], {235, 138, 100, 255}, buildsBarTones.other[2], raritySilver,
}

// Values enter in order. Skipping the count-up never delays input or saving.
func (rows scoreLines) countUp(elapsed float64) (scoreLines, int) {
	total := 0
	for i, r := range rows {
		t := min(1.0, max(0.0, elapsed*4-float64(i)))
		rows[i].points = int(math.Round(float64(r.points) * t * (2 - t)))
		total += rows[i].points
	}
	return rows, total
}

func (ui *UISystem) drawScoreLines(dst *ebiten.Image, box layoutRect, e highscore.Entry, rows scoreLines) {
	labelW, detailW, pointsW := 0, 0, 0
	font := activeUIFont()
	measure := func() {
		labelW, detailW, pointsW = 0, 0, 0
		for _, r := range rows {
			labelW = max(labelW, font.width(r.name))
			detailW = max(detailW, font.width(r.detail))
			pointsW = max(pointsW, font.width("+"+scoreNumber(r.points)))
		}
	}
	measure()
	if box.w < labelW+detailW+pointsW+36 {
		font = font.smallCut()
		measure()
	}
	mx, my := uiCursorPosition()
	x, acc := box.x, 0
	total := max(1, e.Score)
	drawFilledRect(dst, x, box.y, box.w, 6, buildsBarTones.track)
	for i, r := range rows {
		tint := highScorePartTones[i]
		acc += r.points
		edge := box.x + box.w*acc/total
		if edge > x {
			drawFilledRect(dst, x, box.y, edge-x, 6, tint)
		}
		x = edge
		y := box.y + 12 + (box.h-12)*i/len(rows)
		h := box.y + 12 + (box.h-12)*(i+1)/len(rows) - y
		line := layoutRect{box.x, y, box.w, h}
		ty := font.rowTextY(line)
		drawFilledRect(dst, box.x, y+h/2-3, 6, 6, tint)
		drawUITextColoredIn(dst, font, r.name, box.x+12, ty, gameplayInk.text)
		drawUITextColoredIn(dst, font, r.detail, box.x+labelW+22, ty, gameplayInk.muted)
		n := scoreNumber(r.points)
		if i == len(rows)-1 && r.points > 0 {
			n = "+" + n
		}
		drawUITextColoredIn(dst, font, n, box.right()-font.width(n), ty, gameplayInk.heading)
		if i == 0 && isMouseHoveringBox(mx, my, box.x, y, box.right(), y+h) {
			lines := []string{uitext.Text("ui.score_xp_detail", scoreNumber(e.Earnings.FirstXP), scoreNumber(e.Earnings.RepeatXP))}
			if e.OriginalScore > 0 {
				lines = []string{uitext.Text("ui.score_legacy_detail"), uitext.Text("ui.score_legacy_missing")}
			}
			ui.queueTooltip(lines, mx+12, my+8)
		}
	}
}

func (ui *UISystem) drawScoreMonster(dst *ebiten.Image, key string, box layoutRect, animated bool) {
	if ui.game.sprites == nil || key == "" {
		return
	}
	var frame *ebiten.Image
	if animated && monster.MonsterConfig != nil {
		def := monster.MonsterConfig.Monsters[key]
		name := def.GetSpriteFromConfig()
		anim, _ := facingStrip(ui.game.sprites, name, monsterIdleKind)
		if anim == nil {
			anim, _ = facingStrip(ui.game.sprites, name, monsterWalkKind)
		}
		if anim != nil {
			frame = anim.Frames[int(ui.game.uiSeconds()*5)%len(anim.Frames)]
		}
	}
	if frame == nil {
		if mini := MonsterMiniature(key); mini != "" {
			frame = ui.game.sprites.GetSprite(mini)
		}
	}
	if frame == nil {
		return
	}
	if gl := ui.game.gameLoop; gl != nil && gl.renderer != nil {
		rules := config.Scoring()
		for _, rank := range rules.Ranks[len(rules.Ranks)-rules.MetalRanks:] {
			if rank.Monster == key {
				frame = gl.renderer.metalSpriteFrame(frame, goldMaterial{strength: 1}, false)
				break
			}
		}
	}
	drawImageFitted(dst, frame, box)
}

// scoreNext is how far the next rank is. It is empty for an old run whose saved
// rank the present thresholds would not give: one run never shows two ranks.
func scoreNext(e highscore.Entry) string {
	rank, next := config.Scoring().Rank(e.Score)
	switch {
	case rank != e.RankMonster:
		return ""
	case next.Monster == "":
		return uitext.Text("ui.score_top")
	}
	return uitext.Text("ui.score_next", scoreNumber(next.Minimum-e.Score), guildMonsterName(next.Monster))
}

func (ui *UISystem) drawVictoryScore(dst *ebiten.Image, box layoutRect, d highscore.ScoreData) {
	var e highscore.Entry
	e.Record(d)
	e.PlayTime = highscore.FormatPlayTime(d.PlayTime)
	ui.drawThemeFrame(dst, box.x, box.y, box.w, box.h)
	ui.drawCornerDecor(dst, box, decorTopCorners)
	elapsed := float64(ui.game.uiFrameCount-ui.game.victoryPresentedAt) / float64(ui.game.config.GetTPS())
	rows, n := scoreRows(e).countUp(elapsed)
	if ui.game.victoryScoreSaved {
		rows, n = scoreRows(e), e.Score
	}
	left := layoutRect{box.x + 18, box.y + 14, box.w*39/100 - 22, box.h - 28}
	right := layoutRect{left.right() + 24, left.y, box.right() - left.right() - 46, left.h}
	drawFilledRect(dst, left.right()+10, left.y+6, 1, left.h-12, gameplayInk.edge)
	name := guildMonsterName(e.RankMonster)
	drawCenteredTextWithShadow(dst, name, left.x, left.y, left.w, 24, rarityGold)
	size := min(left.w, left.h-52)
	art := layoutRect{left.x + (left.w-size)/2, left.y + 24, size, size}
	drawSoftGlowAround(dst, art.x+size/2, art.y+size/2, 1, 1, size*3/5, rarityGold, 128, 0.83+0.12*math.Sin(elapsed*2))
	ui.drawScoreMonster(dst, e.RankMonster, art, true)
	hint := scoreNext(e)
	font := activeUIFont()
	if font.width(hint) > left.w {
		font = font.smallCut()
	}
	rowTextStyle(false).centeredIn(dst, font, hint, layoutRect{left.x, left.bottom() - 24, left.w, 24}, gameplayInk.muted)
	label := uitext.Text("ui.score_total")
	if e.Earnings.Estimated {
		label = uitext.Text("ui.score_estimate")
	}
	drawUITextColored(dst, label, right.x, right.y+10, gameplayInk.text)
	score := scoreNumber(n)
	drawScaledMetalCenteredText(dst, score, right.right()-uiTextWidth(score)-2, right.y+18, 2, rarityGold)
	ui.drawScoreLines(dst, layoutRect{right.x, right.y + 45, right.w, right.h - 45}, e, rows)
}
