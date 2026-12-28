package storycontext

import (
	"strings"
	"testing"
)

func TestRenderSaysWhatAWriterMustNotMistake(t *testing.T) {
	c := Context{Ledger: LedgerBrief{State: []string{"서진: 위치=산문"}, Changes: []string{"서진: 부상=왼팔"}, Unsettled: []string{"3화"}},
		Entities: []EntityBrief{{Name: "서진", Kind: "character", Summary: "짧게…", Shortened: true}}}
	_, got := Render(c)
	for _, want := range []string{"인물 카드의 속성과 다르면 이쪽이 맞다", "본문을 확인할 것: 3화\n- 서진: 위치=산문", "## 이 씬에서 바뀌는 것", "(요약 줄임)"} {
		if !strings.Contains(got, want) {
			t.Errorf("brief lacks %q:\n%s", want, got)
		}
	}
	_, got = Render(Context{Ledger: LedgerBrief{Undated: true}})
	if !strings.Contains(got, "작중 시점을 모른다") {
		t.Errorf("undated flashback: %s", got)
	}
}

func TestLongCardsAreShortenedFromTheBack(t *testing.T) {
	long := strings.Repeat("가", 900)
	cards := []EntityBrief{{Name: "서진", Summary: long}, {Name: "도윤", Summary: long}, {Name: "우물", Summary: long}}
	shortenCards(cards, 2000)
	total := 0
	for _, c := range cards {
		total += entityCardRunes(c)
	}
	if total > 2000 || cards[0].Shortened || !cards[2].Shortened || cards[2].Summary == "" {
		t.Errorf("total %d, shortened %v %v %v", total, cards[0].Shortened, cards[1].Shortened, cards[2].Shortened)
	}
}
