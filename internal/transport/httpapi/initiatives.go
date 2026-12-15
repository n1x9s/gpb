package httpapi

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/n1x9s/gpb/internal/domain"
)

func (s *Server) create(w http.ResponseWriter, r *http.Request, u domain.User) error {
	var card domain.Card
	if err := body(w, r, &card); err != nil {
		return err
	}
	if err := s.validateReviewer(card.ReviewerID); err != nil {
		return err
	}
	if err := s.validateExecutor(card.ExecutorID); err != nil {
		return err
	}
	result, err := s.initiatives.Create(r.Context(), request(r, u, http.StatusCreated), card)
	return reply(w, http.StatusCreated, result, err)
}

func (s *Server) edit(w http.ResponseWriter, r *http.Request, u domain.User) error {
	var changes domain.EditCard
	if err := body(w, r, &changes); err != nil {
		return err
	}
	if changes.ReviewerID != nil {
		if err := s.validateReviewer(*changes.ReviewerID); err != nil {
			return err
		}
	}
	if changes.ExecutorID != nil {
		if err := s.validateExecutor(*changes.ExecutorID); err != nil {
			return err
		}
	}
	result, err := s.initiatives.Edit(r.Context(), request(r, u, http.StatusOK), r.PathValue("id"), changes)
	return reply(w, http.StatusOK, result, err)
}

func (s *Server) detail(w http.ResponseWriter, r *http.Request, u domain.User) error {
	result, err := s.initiatives.Detail(r.Context(), u, r.PathValue("id"))
	if err == nil {
		result.HistoryURL = "/api/v1/initiatives/" + result.ID + "/history"
	}
	return reply(w, http.StatusOK, result, err)
}

func (s *Server) list(w http.ResponseWriter, r *http.Request, u domain.User) error {
	q := r.URL.Query()
	filter, err := parseFilter(q)
	if err != nil {
		return err
	}
	filter.Participation = q.Get("participation")
	if filter.Participation != "" && filter.Participation != "author" && filter.Participation != "reviewer" && filter.Participation != "observer" {
		return domain.NewError(domain.Invalid, "invalid_participation", "Допустимы author, reviewer и observer.")
	}
	filter.BoardStatus = q.Get("board_status")
	switch filter.BoardStatus {
	case "", "draft", "review", "clarification", "confirmed":
	default:
		return domain.NewError(domain.Invalid, "invalid_board_status", "Неизвестный статус инициативы.")
	}
	if raw := q.Get("quarter"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 4 {
			return domain.NewError(domain.Invalid, "invalid_quarter", "Укажите квартал от 1 до 4.")
		}
		filter.Quarter = n
	}
	filter.Actor = u.ID
	page, err := pagination(q)
	if err != nil {
		return err
	}
	result, err := s.initiatives.List(r.Context(), u, filter, page)
	return reply(w, http.StatusOK, result, err)
}

func (s *Server) history(w http.ResponseWriter, r *http.Request, u domain.User) error {
	page, err := pagination(r.URL.Query())
	if err != nil {
		return err
	}
	versions, err := s.initiatives.History(r.Context(), u, r.PathValue("id"), page)
	return reply(w, http.StatusOK, map[string]any{"versions": versions}, err)
}

func (s *Server) analytics(w http.ResponseWriter, r *http.Request, u domain.User) error {
	filter, err := parseFilter(r.URL.Query())
	if err != nil {
		return err
	}
	q := r.URL.Query()
	filter.Team = strings.TrimSpace(q.Get("team"))
	for key, ptr := range map[string]*int{"effect_year": &filter.EffectYear, "launch_year": &filter.LaunchYear, "quarter": &filter.Quarter} {
		if raw := q.Get(key); raw != "" {
			n, e := strconv.Atoi(raw)
			if e != nil || (key == "quarter" && (n < 1 || n > 4)) || (key != "quarter" && (n < 1900 || n > 2200)) {
				return domain.NewError(domain.Invalid, "invalid_period", "Проверьте год и квартал.")
			}
			*ptr = n
		}
	}
	result, err := s.initiatives.Analytics(r.Context(), u, filter)
	return reply(w, http.StatusOK, result, err)
}

func parseFilter(q url.Values) (domain.Filter, error) {
	f := domain.Filter{Search: strings.TrimSpace(q.Get("q")), Department: q.Get("department"), Stage: q.Get("stage"), Validation: q.Get("validation_status"), Novelty: q.Get("novelty_status")}
	for _, key := range []string{"from", "to"} {
		if q.Get(key) == "" {
			continue
		}
		date, err := time.Parse(time.DateOnly, q.Get(key))
		if err != nil {
			return f, domain.NewError(domain.Invalid, "invalid_date", "Ожидается дата в формате YYYY-MM-DD.")
		}
		if key == "from" {
			f.From = &date
		} else {
			end := date.AddDate(0, 0, 1)
			f.Until = &end
		}
	}
	return f, nil
}

func pagination(q url.Values) (domain.Page, error) {
	page := domain.Page{Limit: 50}
	var err error
	if q.Has("limit") {
		page.Limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || page.Limit < 1 || page.Limit > 200 {
			return page, domain.NewError(domain.Invalid, "invalid_limit", "limit должен быть от 1 до 200.")
		}
	}
	if q.Has("offset") {
		page.Offset, err = strconv.Atoi(q.Get("offset"))
		if err != nil || page.Offset < 0 {
			return page, domain.NewError(domain.Invalid, "invalid_offset", "offset должен быть неотрицательным.")
		}
	}
	return page, nil
}
