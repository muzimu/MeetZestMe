package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"slices"
	"strings"
	"time"
)

const maxIntentMoney = 100000

type numberPatch struct {
	Clear     bool
	Value     float64
	Exclusive bool
}

type constraintPatch struct {
	MinRating *numberPatch
	MinCost   *numberPatch
	MaxCost   *numberPatch
}

type inferredFilters struct {
	MinRating *float64
	MinCost   *float64
	MaxCost   *float64
}

type chatDecision struct {
	Options
	CopyHistory bool
	Intent      string
	Preferences map[string]string
}

type intentPatch struct {
	DependsOnHistory *bool
	Brand            string
	Intent           string
	Preferences      map[string]string
	Reject           bool
	Keyword          *string
	Keywords         []string
	Sort             *string
	Reuse            *bool
	Traffic          *bool
	Departure        *string
	Constraints      constraintPatch
	Inferred         inferredFilters
}

type manualOptions struct {
	Keyword   bool `json:"keyword"`
	Count     bool `json:"count"`
	Sort      bool `json:"sort"`
	MinRating bool `json:"minRating"`
	MinCost   bool `json:"minCost"`
	MaxCost   bool `json:"maxCost"`
	Traffic   bool `json:"traffic"`
	Departure bool `json:"departure"`
}

func decodeObjectFields(raw []byte, allowed func(string) bool) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return nil, errors.New("expected JSON object")
	}
	fields := map[string]json.RawMessage{}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		key, ok := token.(string)
		if !ok {
			return nil, errors.New("expected object key")
		}
		if _, exists := fields[key]; exists {
			return nil, fmt.Errorf("duplicate field %q", key)
		}
		if !allowed(key) {
			return nil, fmt.Errorf("unknown field %q", key)
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		fields[key] = value
	}
	token, err = decoder.Token()
	if err != nil {
		return nil, err
	}
	if delim, ok := token.(json.Delim); !ok || delim != '}' {
		return nil, errors.New("expected end of JSON object")
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("unexpected trailing JSON")
	}
	return fields, nil
}

func rawIsNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func decodeJSONBool(raw json.RawMessage) (bool, error) {
	if rawIsNull(raw) {
		return false, errors.New("expected boolean")
	}
	var value bool
	if err := json.Unmarshal(raw, &value); err != nil {
		return false, errors.New("expected boolean")
	}
	return value, nil
}

func decodeJSONString(raw json.RawMessage) (string, error) {
	if rawIsNull(raw) {
		return "", errors.New("expected string")
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", errors.New("expected string")
	}
	return value, nil
}

func decodeJSONNumber(raw json.RawMessage) (float64, error) {
	if rawIsNull(raw) {
		return 0, errors.New("expected number")
	}
	var value float64
	if err := json.Unmarshal(raw, &value); err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, errors.New("expected finite number")
	}
	return value, nil
}

func decodeNumberPatch(raw json.RawMessage, maximum float64) (numberPatch, error) {
	fields, err := decodeObjectFields(raw, func(key string) bool {
		return key == "value" || key == "clear" || key == "exclusive"
	})
	if err != nil {
		return numberPatch{}, err
	}
	clearRaw, hasClear := fields["clear"]
	valueRaw, hasValue := fields["value"]
	exclusiveRaw, hasExclusive := fields["exclusive"]
	if hasClear {
		if hasValue || hasExclusive {
			return numberPatch{}, errors.New("clear cannot be combined with value or exclusive")
		}
		clear, err := decodeJSONBool(clearRaw)
		if err != nil || !clear {
			return numberPatch{}, errors.New("clear must be true")
		}
		return numberPatch{Clear: true}, nil
	}
	if !hasValue {
		return numberPatch{}, errors.New("missing constraint value")
	}
	value, err := decodeJSONNumber(valueRaw)
	if err != nil || value <= 0 || value > maximum {
		return numberPatch{}, errors.New("constraint value out of range")
	}
	patch := numberPatch{Value: value}
	if hasExclusive {
		patch.Exclusive, err = decodeJSONBool(exclusiveRaw)
		if err != nil {
			return numberPatch{}, err
		}
	}
	return patch, nil
}

func decodeConstraints(raw json.RawMessage) (constraintPatch, error) {
	fields, err := decodeObjectFields(raw, func(key string) bool {
		return key == "minRating" || key == "minCost" || key == "maxCost"
	})
	if err != nil {
		return constraintPatch{}, err
	}
	var patch constraintPatch
	if value, ok := fields["minRating"]; ok {
		item, err := decodeNumberPatch(value, 5)
		if err != nil {
			return constraintPatch{}, err
		}
		patch.MinRating = &item
	}
	if value, ok := fields["minCost"]; ok {
		item, err := decodeNumberPatch(value, maxIntentMoney)
		if err != nil {
			return constraintPatch{}, err
		}
		patch.MinCost = &item
	}
	if value, ok := fields["maxCost"]; ok {
		item, err := decodeNumberPatch(value, maxIntentMoney)
		if err != nil {
			return constraintPatch{}, err
		}
		patch.MaxCost = &item
	}
	return patch, nil
}

func decodeInferred(raw json.RawMessage) (inferredFilters, error) {
	fields, err := decodeObjectFields(raw, func(key string) bool {
		return key == "minRating" || key == "minCost" || key == "maxCost"
	})
	if err != nil {
		return inferredFilters{}, err
	}
	var patch inferredFilters
	decode := func(key string, maximum float64) (*float64, error) {
		value, ok := fields[key]
		if !ok {
			return nil, nil
		}
		number, err := decodeJSONNumber(value)
		if err != nil || number <= 0 || number > maximum {
			return nil, errors.New("inferred value out of range")
		}
		return &number, nil
	}
	if patch.MinRating, err = decode("minRating", 5); err != nil {
		return inferredFilters{}, err
	}
	if patch.MinCost, err = decode("minCost", maxIntentMoney); err != nil {
		return inferredFilters{}, err
	}
	if patch.MaxCost, err = decode("maxCost", maxIntentMoney); err != nil {
		return inferredFilters{}, err
	}
	return patch, nil
}

func validChatIntent(intent string) bool {
	switch intent {
	case "search", "refine", "sort", "compare", "followup", "refresh":
		return true
	}
	return false
}

func preferenceKey(name string) bool {
	return name == "taste" || name == "avoid" || name == "facilities" || name == "area" || name == "occasion"
}

func decodeIntent(content []byte) (intentPatch, error) {
	fields, err := decodeObjectFields(content, func(key string) bool {
		switch key {
		case "intent", "dependsOnHistory", "brand", "preferences", "reject", "keyword", "keywords", "sort", "reuse", "traffic", "departure", "constraints", "inferred":
			return true
		default:
			return false
		}
	})
	if err != nil {
		return intentPatch{}, err
	}
	var patch intentPatch
	if raw, ok := fields["brand"]; ok {
		patch.Brand, err = decodeJSONString(raw)
		if err != nil || !valid(patch.Brand, 80) {
			return intentPatch{}, errors.New("invalid brand")
		}
	}
	if raw, ok := fields["intent"]; ok {
		patch.Intent, err = decodeJSONString(raw)
		if err != nil {
			return intentPatch{}, err
		}
		if !validChatIntent(patch.Intent) {
			return intentPatch{}, errors.New("invalid intent")
		}
	}
	if raw, ok := fields["preferences"]; ok {
		fields, err := decodeObjectFields(raw, preferenceKey)
		if err != nil {
			return intentPatch{}, err
		}
		patch.Preferences = make(map[string]string)
		for key, value := range fields {
			text, err := decodeJSONString(value)
			if err != nil || len([]rune(text)) > 80 {
				return intentPatch{}, errors.New("invalid preference")
			}
			patch.Preferences[key] = strings.TrimSpace(text)
		}
	}
	if value, ok := fields["reject"]; ok {
		if patch.Reject, err = decodeJSONBool(value); err != nil {
			return intentPatch{}, err
		}
	}
	if value, ok := fields["keyword"]; ok {
		keyword, err := decodeJSONString(value)
		if err != nil {
			return intentPatch{}, err
		}
		keyword = strings.TrimSpace(keyword)
		if len([]rune(keyword)) > 160 {
			return intentPatch{}, errors.New("keyword is too long")
		}
		if keyword != "" {
			patch.Keyword = &keyword
		}
	}
	if value, ok := fields["keywords"]; ok {
		var list []string
		if rawIsNull(value) || json.Unmarshal(value, &list) != nil || len(list) == 0 || len(list) > 5 {
			return intentPatch{}, errors.New("invalid keywords")
		}
		for _, item := range list {
			item = strings.TrimSpace(item)
			if item == "" || len([]rune(item)) > 80 {
				return intentPatch{}, errors.New("invalid keywords")
			}
			if !slices.Contains(patch.Keywords, item) {
				patch.Keywords = append(patch.Keywords, item)
			}
		}
	}
	if value, ok := fields["sort"]; ok {
		sort, err := decodeJSONString(value)
		if err != nil {
			return intentPatch{}, err
		}
		if !validSort(sort) {
			return intentPatch{}, errors.New("invalid sort")
		}
		patch.Sort = &sort
	}
	if value, ok := fields["dependsOnHistory"]; ok {
		depends, err := decodeJSONBool(value)
		if err != nil {
			return intentPatch{}, err
		}
		patch.DependsOnHistory = &depends
	}
	if value, ok := fields["reuse"]; ok {
		reuse, err := decodeJSONBool(value)
		if err != nil {
			return intentPatch{}, err
		}
		patch.Reuse = &reuse
	}
	if value, ok := fields["traffic"]; ok {
		traffic, err := decodeJSONBool(value)
		if err != nil {
			return intentPatch{}, err
		}
		patch.Traffic = &traffic
	}
	if value, ok := fields["departure"]; ok {
		departure, err := decodeJSONString(value)
		if err != nil {
			return intentPatch{}, err
		}
		departure = strings.TrimSpace(departure)
		if departure != "" {
			if len(departure) != 5 {
				return intentPatch{}, errors.New("invalid departure")
			}
			if _, err := time.Parse("15:04", departure); err != nil {
				return intentPatch{}, errors.New("invalid departure")
			}
		}
		patch.Departure = &departure
	}
	if value, ok := fields["constraints"]; ok {
		if patch.Constraints, err = decodeConstraints(value); err != nil {
			return intentPatch{}, err
		}
	}
	if value, ok := fields["inferred"]; ok {
		if patch.Inferred, err = decodeInferred(value); err != nil {
			return intentPatch{}, err
		}
	}
	return patch, nil
}

func parseIntentContent(content string) (intentPatch, error) {
	if strings.TrimSpace(content) == "" {
		return intentPatch{}, bad("模型未返回需求解析结果，请重试")
	}
	patch, err := decodeIntent([]byte(content))
	if err != nil {
		log.Printf("intent JSON rejected: %v", err)
		return intentPatch{}, bad("模型返回的需求格式有误，请重试")
	}
	return patch, nil
}

func baseIntentOptions(e Event, in chatInput) (Options, map[string]bool) {
	manual := map[string]bool{}
	if e.Result == nil {
		opts := in.Options
		opts.Reuse = false
		if in.Manual != nil {
			for name, set := range map[string]bool{
				"minRating": in.Manual.MinRating,
				"minCost":   in.Manual.MinCost,
				"maxCost":   in.Manual.MaxCost,
			} {
				if set {
					manual[name] = true
				}
			}
		}
		return opts, manual
	}
	old := e.Result.Options
	opts := old
	opts.Reuse = false
	if in.Manual != nil {
		flags := in.Manual
		if flags.Keyword {
			opts.Keyword, opts.Brand, opts.Keywords = in.Options.Keyword, in.Options.Brand, nil
		}
		if flags.Count {
			opts.Count = in.Options.Count
		}
		if flags.Sort {
			opts.Sort = in.Options.Sort
		}
		if flags.MinRating {
			opts.MinRating, opts.MinRatingExclusive = in.Options.MinRating, in.Options.MinRatingExclusive
			manual["minRating"] = true
		}
		if flags.MinCost {
			opts.MinCost, opts.MinCostExclusive = in.Options.MinCost, in.Options.MinCostExclusive
			manual["minCost"] = true
		}
		if flags.MaxCost {
			opts.MaxCost, opts.MaxCostExclusive = in.Options.MaxCost, in.Options.MaxCostExclusive
			manual["maxCost"] = true
		}
		if flags.Traffic {
			opts.Traffic = in.Options.Traffic
		}
		if flags.Departure {
			opts.Departure = in.Options.Departure
		}
		return opts, manual
	}
	incoming := in.Options
	if incoming.Keyword != old.Keyword {
		opts.Keyword, opts.Brand, opts.Keywords = incoming.Keyword, incoming.Brand, nil
	}
	if incoming.Count > 0 && incoming.Count != old.Count {
		opts.Count = incoming.Count
	}
	if incoming.Sort != "" && incoming.Sort != old.Sort {
		opts.Sort = incoming.Sort
	}
	if incoming.MinRating != old.MinRating || incoming.MinRatingExclusive != old.MinRatingExclusive {
		opts.MinRating, opts.MinRatingExclusive = incoming.MinRating, incoming.MinRatingExclusive
		manual["minRating"] = true
	}
	if incoming.MinCost != old.MinCost || incoming.MinCostExclusive != old.MinCostExclusive {
		opts.MinCost, opts.MinCostExclusive = incoming.MinCost, incoming.MinCostExclusive
		manual["minCost"] = true
	}
	if incoming.MaxCost != old.MaxCost || incoming.MaxCostExclusive != old.MaxCostExclusive {
		opts.MaxCost, opts.MaxCostExclusive = incoming.MaxCost, incoming.MaxCostExclusive
		manual["maxCost"] = true
	}
	if incoming.Traffic != old.Traffic {
		opts.Traffic = incoming.Traffic
	}
	if incoming.Departure != old.Departure {
		opts.Departure = incoming.Departure
	}
	return opts, manual
}

func applyConstraintPatch(opts *Options, patch constraintPatch) {
	if patch.MinRating != nil {
		if patch.MinRating.Clear {
			opts.MinRating, opts.MinRatingExclusive = 0, false
		} else {
			opts.MinRating, opts.MinRatingExclusive = patch.MinRating.Value, patch.MinRating.Exclusive
		}
	}
	if patch.MinCost != nil {
		if patch.MinCost.Clear {
			opts.MinCost, opts.MinCostExclusive = 0, false
		} else {
			opts.MinCost, opts.MinCostExclusive = patch.MinCost.Value, patch.MinCost.Exclusive
		}
	}
	if patch.MaxCost != nil {
		if patch.MaxCost.Clear {
			opts.MaxCost, opts.MaxCostExclusive = 0, false
		} else {
			opts.MaxCost, opts.MaxCostExclusive = patch.MaxCost.Value, patch.MaxCost.Exclusive
		}
	}
}

func applyInferredFilters(opts *Options, patch constraintPatch, inferred inferredFilters, manual map[string]bool) {
	if patch.MinRating == nil && !manual["minRating"] && opts.MinRating == 0 && inferred.MinRating != nil {
		opts.MinRating, opts.MinRatingExclusive = *inferred.MinRating, false
	}
	if patch.MinCost == nil && !manual["minCost"] && opts.MinCost == 0 && inferred.MinCost != nil {
		if opts.MaxCost <= 0 || meetsMaximum(*inferred.MinCost, opts.MaxCost, opts.MaxCostExclusive) {
			opts.MinCost, opts.MinCostExclusive = *inferred.MinCost, false
		}
	}
	if patch.MaxCost == nil && !manual["maxCost"] && opts.MaxCost == 0 && inferred.MaxCost != nil {
		if opts.MinCost <= 0 || meetsMinimum(*inferred.MaxCost, opts.MinCost, opts.MinCostExclusive) {
			opts.MaxCost, opts.MaxCostExclusive = *inferred.MaxCost, false
		}
	}
}

func sameReuseOptions(opts, existing Options) bool {
	return opts.Keyword == existing.Keyword && searchBrand(opts) == searchBrand(existing) &&
		slices.Equal(opts.Keywords, existing.Keywords) &&
		opts.Count == existing.Count &&
		opts.MinRating == existing.MinRating &&
		opts.MinRatingExclusive == existing.MinRatingExclusive &&
		opts.MinCost == existing.MinCost &&
		opts.MinCostExclusive == existing.MinCostExclusive &&
		opts.MaxCost == existing.MaxCost &&
		opts.MaxCostExclusive == existing.MaxCostExclusive &&
		opts.Traffic == existing.Traffic &&
		opts.Departure == existing.Departure
}

func resolveIntent(e Event, in chatInput, patch intentPatch) (chatDecision, error) {
	if patch.Reject {
		return chatDecision{}, bad("我只能帮助选择聚会地点和安排出行")
	}
	opts, manual := baseIntentOptions(e, in)
	// 点名多个地点时逐个搜索再对比，不走单关键词修复和品牌过滤。
	if len(patch.Keywords) > 0 {
		opts.Keywords, opts.Keyword, opts.Brand = patch.Keywords, "", ""
		patch.Keyword, patch.Brand = nil, ""
	}
	if patch.Keyword != nil && patch.Intent != "compare" && patch.Intent != "followup" && patch.Intent != "sort" {
		opts.Keyword = repairContextKeyword(in.Question, *patch.Keyword, e)
		opts.Keywords = nil
		if opts.Keyword != in.Options.Keyword {
			opts.Brand = ""
		}
		if patch.Brand != "" && strings.Contains(normalizedName(in.Question), normalizedName(patch.Brand)) {
			opts.Brand = patch.Brand
		}
	}
	if patch.Sort != nil {
		opts.Sort = *patch.Sort
	}
	if patch.Traffic != nil {
		opts.Traffic = *patch.Traffic
	}
	if patch.Departure != nil {
		opts.Departure = *patch.Departure
	}
	// 追问、比较和排序只读取当前候选，模型即使返回条件也不改变筛选。
	if patch.Intent != "followup" && patch.Intent != "compare" && patch.Intent != "sort" {
		applyConstraintPatch(&opts, patch.Constraints)
		applyInferredFilters(&opts, patch.Constraints, patch.Inferred, manual)
	}
	intent := patch.Intent
	// 兼容只返回 reuse 或只返回筛选字段的模型。显式新搜索和换一批总是新建。
	if intent == "" && patch.Reuse != nil && !*patch.Reuse && patch.Keyword != nil {
		intent = "search"
	}
	opts.Reuse = intent != "search" && intent != "refresh" && e.ActivePlan > 0 && !e.Stale &&
		e.Result != nil && len(e.Result.Candidates) > 0 && sameReuseOptions(opts, e.Result.Options)
	if opts.Reuse {
		if intent == "" || intent == "refine" {
			intent = "followup"
			if patch.Sort != nil {
				intent = "sort"
			}
		}
	} else if intent != "refresh" {
		if e.Result == nil || opts.Keyword != e.Result.Options.Keyword || intent == "search" {
			intent = "search"
		} else {
			intent = "refine"
		}
	}
	// 点名地点总是新建方案，候选数至少容纳每个关键词。
	if len(opts.Keywords) > 0 {
		intent, opts.Reuse = "search", false
		opts.Count = max(opts.Count, len(opts.Keywords))
	}
	// 先判定是否复用，避免把旧方案的少量候选带到新搜索，或因默认数量变化把追问变成搜索。
	if !opts.Reuse && e.Result != nil {
		inherited := in.Manual != nil && !in.Manual.Count || in.Manual == nil && opts.Count == e.Result.Options.Count
		if inherited {
			opts.Count = max(defaultCandidateCount, opts.Count)
		}
	}
	if !opts.Reuse && strings.TrimSpace(opts.Keyword) == "" && len(opts.Keywords) == 0 {
		return chatDecision{}, bad("请简要说明想去的地点类型")
	}
	if err := validateOptions(&opts, e); err != nil {
		return chatDecision{}, err
	}
	// 兼容未返回依赖标记的模型和快捷指令，仅换一批或省略目标的筛选延续讨论。
	depends := intent == "refresh" || (intent == "refine" && patch.Keyword == nil && !keywordMentioned(in.Question, opts.Keyword))
	if patch.DependsOnHistory != nil {
		depends = *patch.DependsOnHistory
	}
	return chatDecision{
		Options: opts, Intent: intent, Preferences: patch.Preferences,
		CopyHistory: depends && !opts.Reuse && e.ActivePlan > 0,
	}, nil
}
