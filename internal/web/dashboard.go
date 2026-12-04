package web

import (
	"context"
	"net/http"

	"github.com/xingtianwuganqi/go-admin-framework/core"
	"github.com/xingtianwuganqi/go-admin-framework/internal/viewmodel"
	"github.com/xingtianwuganqi/go-admin-framework/ui/pages"
)

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request, requestID string) {
	a, ok := s.requireAuth(w, r, requestID)
	if !ok {
		return
	}
	vm := viewmodel.Dashboard{
		Page: s.basePage(r, a, "Dashboard", s.cfg.BasePath+"/"),
	}
	dashboard, registered := s.reg.Dashboard()
	if registered {
		ctx, cancel := context.WithTimeout(r.Context(), s.cfg.QueryTimeout)
		cards, err := dashboard.Cards(ctx, a.principal)
		cancel()
		if err != nil {
			s.logger.Error("admin: dashboard cards failed", "request_id", requestID, "error", err)
			vm.CardsUnavailable = true
		} else {
			for _, c := range cards {
				vm.Cards = append(vm.Cards, viewmodel.Card{Label: c.Label, Value: c.Value, Description: c.Description})
			}
		}
	}
	for _, d := range s.reg.List() {
		if !d.Allows(core.OpList) {
			continue
		}
		allowed, err := s.authorize(r.Context(), a.principal, core.AccessRequest{Resource: d.Name(), Operation: core.OpList})
		if err != nil {
			s.logger.Error("admin: dashboard authorization error", "request_id", requestID, "error", err)
			continue
		}
		if !allowed {
			continue
		}
		vm.Resources = append(vm.Resources, viewmodel.ResourceLink{
			Label: d.Label(), Description: d.Description(), Href: resourceBase(s, d),
		})
	}
	s.render(w, r, http.StatusOK, pages.Dashboard(vm))
}
