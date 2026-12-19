package app

import "testing"

func TestRepairContextKeywordDropsCopiedVenueForBroadRequest(t *testing.T) {
	const copied = "哈马尔罕·丝路美食清真餐厅(大钟寺店)"
	event := Event{Result: &Result{
		Options: Options{Keyword: copied},
		Candidates: []Candidate{{Place: Place{
			Name:     "哈马尔罕·丝路美食清真·异国风情主题餐厅(大钟寺店)",
			Category: "新疆菜",
		}}},
	}}
	if got := repairContextKeyword("找好吃的", copied, event); got != "美食" {
		t.Fatalf("broad request keyword = %q, want 美食", got)
	}
	if got := repairContextKeyword("想吃哈马尔罕", copied, event); got != copied {
		t.Fatalf("explicit venue keyword = %q, want original", got)
	}
	if got := repairContextKeyword("换一家类似的", copied, event); got != "新疆菜" {
		t.Fatalf("similar request keyword = %q, want 新疆菜", got)
	}
	event.Result.Options.Keyword = "新疆菜"
	if got := repairContextKeyword("找好吃的", "新疆菜", event); got != "美食" {
		t.Fatalf("broad request after category search = %q, want 美食", got)
	}
}

func TestBroadSearchKeywordKeepsSpecificFoodCategory(t *testing.T) {
	if got := broadSearchKeyword("找家江西菜馆，评分高一点"); got != "江西菜" {
		t.Fatalf("keyword = %q, want 江西菜", got)
	}
}
