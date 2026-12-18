package main

import (
	"net/http"
	"strconv"
)

const (
	defaultAIUsageLimit = 100
	maxAIUsageLimit     = 200
)

type aiUsageView struct {
	ID        int    `json:"id"`
	Time      int64  `json:"time"`
	Day       string `json:"day"`
	UserID    int    `json:"user_id"`
	Name      string `json:"name"`
	Username  string `json:"username"`
	Avatar    string `json:"avatar"`
	Model     string `json:"model"`
	Remaining int    `json:"remaining"`
	Quota     int    `json:"quota"`
}

func (a *app) aiUsage(r *http.Request, _ actor) (any, error) {
	limit := defaultAIUsageLimit
	if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > maxAIUsageLimit {
			return nil, bad("无效的分页参数")
		}
		limit = value
	}
	before := 0
	if raw := r.URL.Query().Get("before"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 {
			return nil, bad("无效的分页参数")
		}
		before = value
	}

	query := a.db.Model(&AIUsageLog{}).Order("id DESC").Limit(limit + 1)
	if before > 0 {
		query = query.Where("id < ?", before)
	}
	var logs []AIUsageLog
	if err := query.Find(&logs).Error; err != nil {
		return nil, err
	}
	hasMore := len(logs) > limit
	if hasMore {
		logs = logs[:limit]
	}
	nextBefore := 0
	if hasMore && len(logs) > 0 {
		nextBefore = logs[len(logs)-1].ID
	}

	var total int64
	if err := a.db.Model(&AIUsageLog{}).Count(&total).Error; err != nil {
		return nil, err
	}

	userIDs := make([]int, 0, len(logs))
	seen := map[int]bool{}
	for _, log := range logs {
		if !seen[log.UID] {
			seen[log.UID] = true
			userIDs = append(userIDs, log.UID)
		}
	}
	users := map[int]User{}
	if len(userIDs) > 0 {
		var records []User
		if err := a.db.Select("id", "name", "username", "avatar").Where("id IN ?", userIDs).Find(&records).Error; err != nil {
			return nil, err
		}
		for _, user := range records {
			users[user.ID] = user
		}
	}

	rows := make([]aiUsageView, 0, len(logs))
	for _, log := range logs {
		user := users[log.UID]
		name := user.Name
		if name == "" {
			name = "已删除用户"
		}
		rows = append(rows, aiUsageView{
			ID:        log.ID,
			Time:      log.Created,
			Day:       log.Day,
			UserID:    log.UID,
			Name:      name,
			Username:  user.Username,
			Avatar:    user.Avatar,
			Model:     log.Model,
			Remaining: log.Remaining,
			Quota:     log.Quota,
		})
	}

	return object{
		"records":     rows,
		"has_more":    hasMore,
		"next_before": nextBefore,
		"total":       total,
	}, nil
}
