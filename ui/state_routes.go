package ui

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"github.com/learningdog1/ada_prune/internal/admin"
	"github.com/learningdog1/ada_prune/internal/store"
)

// openRouteForm starts a new route model. Every model starts unselected so the
// operator sees the whole catalogue and picks deliberately.
func (s *uiState) openRouteForm() {
	s.routeFormOpen = true
	s.routeFormIsNew = true
	s.routeFormID = 0
	s.routeFormName = ""
	s.routeFormStrategy = store.StrategyPriority
	s.routeFormRemark = ""
	s.routeFormEnabled = true
	s.routeFormError = ""
	s.routeFormSaving = false
	s.routeFormMembers = make(map[int64]*routeMemberDraft, len(s.models))
	for _, m := range s.models {
		s.routeFormMembers[m.ID] = &routeMemberDraft{Weight: 1, WeightText: "1", Enabled: true}
	}
	s.routeFormOrder = nil
}

// openEditRoute fills the form from an existing route, preserving member
// weight and each member's enabled flag. The chain order rebuilds from the
// stored priorities: higher priority sits higher in the chain.
func (s *uiState) openEditRoute(index int) {
	rows := s.routeModels
	if index < 0 || index >= len(rows) {
		return
	}
	r := rows[index]
	s.routeFormOpen = true
	s.routeFormIsNew = false
	s.routeFormID = r.ID
	s.routeFormName = r.Name
	s.routeFormStrategy = r.Strategy
	s.routeFormRemark = r.Remark
	s.routeFormEnabled = r.Enabled
	s.routeFormError = ""
	s.routeFormSaving = false
	s.routeFormMembers = make(map[int64]*routeMemberDraft, len(s.models))
	for _, m := range s.models {
		s.routeFormMembers[m.ID] = &routeMemberDraft{Weight: 1, WeightText: "1", Enabled: true}
	}
	s.routeFormOrder = nil
	members := append([]store.RouteModelMember(nil), r.Members...)
	// The contract tries members by priority descending; the chain mirrors
	// that, top first. The sort is stable, so equal priorities keep their
	// stored order.
	sort.SliceStable(members, func(i, j int) bool {
		return members[i].Priority > members[j].Priority
	})
	for _, member := range members {
		draft, ok := s.routeFormMembers[member.ModelID]
		if !ok {
			continue
		}
		draft.Selected = true
		draft.Weight = member.Weight
		draft.WeightText = strconv.Itoa(member.Weight)
		draft.Enabled = member.Enabled
		s.routeFormOrder = append(s.routeFormOrder, member.ModelID)
	}
}

// routeToggleMember selects or unselects one catalogue model. Selecting
// appends to the chain's tail; unselecting removes it. It owns both sides of
// the state — the catalogue's checkbox and the chain — so every caller sees
// the same picture.
func (s *uiState) routeToggleMember(modelID int64, selected bool) {
	if draft := s.routeFormMembers[modelID]; draft != nil {
		draft.Selected = selected
	}
	if selected {
		for _, id := range s.routeFormOrder {
			if id == modelID {
				return
			}
		}
		s.routeFormOrder = append(s.routeFormOrder, modelID)
		return
	}
	for i, id := range s.routeFormOrder {
		if id == modelID {
			s.routeFormOrder = append(s.routeFormOrder[:i], s.routeFormOrder[i+1:]...)
			return
		}
	}
}

// routeMoveMember swaps one chain member with its upper or lower neighbor, so
// the failover order is one click instead of a mental arithmetic on numbers.
func (s *uiState) routeMoveMember(modelID int64, up bool) {
	for i, id := range s.routeFormOrder {
		if id != modelID {
			continue
		}
		target := i - 1
		if !up {
			target = i + 1
		}
		if target < 0 || target >= len(s.routeFormOrder) {
			return
		}
		s.routeFormOrder[i], s.routeFormOrder[target] = s.routeFormOrder[target], s.routeFormOrder[i]
		return
	}
}

// routeSelectAll selects the whole catalogue for the open form, in catalogue
// order.
func (s *uiState) routeSelectAll() {
	for _, m := range s.models {
		draft := s.routeFormMembers[m.ID]
		if draft == nil {
			continue
		}
		draft.Selected = true
		s.routeToggleMember(m.ID, true)
	}
}

// routeClearMembers unselects everything.
func (s *uiState) routeClearMembers() {
	s.routeFormOrder = nil
	for _, draft := range s.routeFormMembers {
		draft.Selected = false
	}
}

// routeMemberCount counts the selected members of the open form.
func (s *uiState) routeMemberCount() int {
	return len(s.routeFormOrder)
}

// saveRouteForm validates the draft and creates or updates the route model.
// The chain order derives each member's priority: the contract tries members
// by priority descending, so the top of the chain gets the largest number.
func (s *uiState) saveRouteForm() {
	if s.routeFormSaving {
		return
	}
	name := strings.TrimSpace(s.routeFormName)
	if name == "" {
		s.routeFormError = "路由模型 ID 不能为空"
		return
	}

	strategy := s.routeFormStrategy
	if strategy == "" {
		strategy = store.StrategyPriority
	}
	n := len(s.routeFormOrder)
	members := make([]admin.RouteMemberInput, 0, n)
	for i, id := range s.routeFormOrder {
		draft := s.routeFormMembers[id]
		if draft == nil {
			continue
		}
		weight := draft.Weight
		if strategy == store.StrategyWeighted {
			parsed, err := strconv.Atoi(strings.TrimSpace(draft.WeightText))
			if err != nil || parsed < 1 || parsed > 10000 {
				s.routeFormError = "成员权重需是 1–10000 的整数"
				return
			}
			weight = parsed
		}
		if weight <= 0 {
			weight = 1
		}
		enabled := draft.Enabled
		members = append(members, admin.RouteMemberInput{
			ModelID:  id,
			Priority: n - i,
			Weight:   weight,
			Enabled:  &enabled,
		})
	}
	if len(members) == 0 {
		s.routeFormError = "至少选择一个成员模型"
		return
	}

	enabled := s.routeFormEnabled
	in := admin.RouteModelInput{
		Name:     name,
		Strategy: strategy,
		Enabled:  &enabled,
		Remark:   strings.TrimSpace(s.routeFormRemark),
		Members:  members,
	}

	isNew, id := s.routeFormIsNew, s.routeFormID
	s.routeFormError = ""
	s.routeFormSaving = true
	go func() {
		var saveErr error
		if isNew {
			_, saveErr = s.app.Admin.CreateRouteModel(context.Background(), in)
		} else {
			_, saveErr = s.app.Admin.UpdateRouteModel(context.Background(), id, in)
		}
		if s.win == nil {
			return
		}
		s.win.Update(func() {
			s.routeFormSaving = false
			if saveErr != nil {
				s.routeFormError = saveErr.Error()
				return
			}
			s.routeFormOpen = false
			label := "路由模型已创建："
			if !isNew {
				label = "路由模型已保存："
			}
			s.flash(label+name, false)
			s.reload()
		})
	}()
}

// routeInput rebuilds an update payload from a stored route, changing only the
// enabled flag. Member enabled states and weights are preserved.
func (s *uiState) routeInput(r store.RouteModel, enabled bool) admin.RouteModelInput {
	members := make([]admin.RouteMemberInput, 0, len(r.Members))
	for _, m := range r.Members {
		memberEnabled := m.Enabled
		members = append(members, admin.RouteMemberInput{
			ModelID:  m.ModelID,
			Priority: m.Priority,
			Weight:   m.Weight,
			Enabled:  &memberEnabled,
		})
	}
	return admin.RouteModelInput{
		Name:     r.Name,
		Strategy: r.Strategy,
		Enabled:  &enabled,
		Remark:   r.Remark,
		Members:  members,
	}
}

func (s *uiState) toggleRoute(index int, enabled bool) {
	rows := s.routeModels
	if index < 0 || index >= len(rows) {
		return
	}
	in := s.routeInput(rows[index], enabled)
	id := rows[index].ID
	s.run("更新路由模型", func() error {
		_, err := s.app.Admin.UpdateRouteModel(context.Background(), id, in)
		return err
	})
}

func (s *uiState) deleteRoute(index int) {
	rows := s.routeModels
	if index < 0 || index >= len(rows) {
		return
	}
	id := rows[index].ID
	name := rows[index].Name
	s.confirm("删除路由模型「"+name+"」？",
		"客户端请求这个 ID 的流量将立即失去路由，成员关系随级联删除。此操作不可撤销。",
		"删除", func() {
			s.run("删除路由模型", func() error {
				return s.app.Admin.DeleteRouteModel(context.Background(), id)
			})
		})
}

// routeRoutable reports whether any enabled member can serve right now: the
// model is enabled, its provider is enabled and it has an active credential.
func (s *uiState) routeRoutable(r store.RouteModel) bool {
	if !r.Enabled {
		return false
	}
	routable := make(map[int64]bool, len(s.models))
	for _, m := range s.models {
		routable[m.ID] = m.Routable
	}
	for _, member := range r.Members {
		if member.Enabled && routable[member.ModelID] {
			return true
		}
	}
	return false
}
