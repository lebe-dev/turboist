package dto

import "github.com/lebe-dev/turboist/internal/model"

type CreateProjectRequest struct {
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Color       string   `json:"color"`
	Labels      []string `json:"labels"`
	ProjectType string   `json:"projectType"`
}

type PatchProjectRequest struct {
	Title           *string   `json:"title"`
	Description     *string   `json:"description"`
	Color           *string   `json:"color"`
	ContextID       *int64    `json:"contextId"`
	Labels          *[]string `json:"labels"`
	IsPrivate       *bool     `json:"isPrivate"`
	TodayLockExempt *bool     `json:"todayLockExempt"`
	WeekLockExempt  *bool     `json:"weekLockExempt"`
	ProjectType     *string   `json:"projectType"`
}

type LockProjectRequest struct {
	Until string `json:"until"`
}

type ProjectDTO struct {
	ID              int64      `json:"id"`
	ContextID       int64      `json:"contextId"`
	Title           string     `json:"title"`
	Description     string     `json:"description"`
	Color           string     `json:"color"`
	Status          string     `json:"status"`
	ProjectType     string     `json:"projectType"`
	IsPinned        bool       `json:"isPinned"`
	PinnedAt        *string    `json:"pinnedAt"`
	IsPrivate       bool       `json:"isPrivate"`
	TodayLockExempt bool       `json:"todayLockExempt"`
	WeekLockExempt  bool       `json:"weekLockExempt"`
	WorkLockedUntil *string    `json:"workLockedUntil"`
	TroikiCategory  *string    `json:"troikiCategory"`
	Labels          []LabelDTO `json:"labels"`
	CreatedAt       string     `json:"createdAt"`
	UpdatedAt       string     `json:"updatedAt"`
}

func ProjectFromModel(p model.Project) ProjectDTO {
	labels := make([]LabelDTO, len(p.Labels))
	for i, l := range p.Labels {
		labels[i] = LabelFromModel(l)
	}
	var troikiCat *string
	if p.TroikiCategory != nil {
		s := string(*p.TroikiCategory)
		troikiCat = &s
	}
	pt := p.Type
	if pt == "" {
		pt = model.ProjectTypeGeneric
	}
	return ProjectDTO{
		ID:              p.ID,
		ContextID:       p.ContextID,
		Title:           p.Title,
		Description:     p.Description,
		Color:           p.Color,
		Status:          string(p.Status),
		ProjectType:     string(pt),
		IsPinned:        p.IsPinned,
		PinnedAt:        FormatTimePtr(p.PinnedAt),
		IsPrivate:       p.IsPrivate,
		TodayLockExempt: p.TodayLockExempt,
		WeekLockExempt:  p.WeekLockExempt,
		WorkLockedUntil: FormatTimePtr(p.WorkLockedUntil),
		TroikiCategory:  troikiCat,
		Labels:          labels,
		CreatedAt:       FormatTime(p.CreatedAt),
		UpdatedAt:       FormatTime(p.UpdatedAt),
	}
}
