package main

import (
	"errors"
	"math"
	"net/http"

	"github.com/mesud128/addis-eats-backend/internal/menu"
)

// @Summary		List dishes
// @Description	Returns a paginated, filterable list of menu items.
// @Tags			dishes
// @Produce		json
// @Param			fasting	query		bool	false	"Filter by fasting status"
// @Param			sort	query		string	false	"Sort field (name, -name, price, -price)"	default(name)
// @Param			page	query		int		false	"Page number"								default(1)
// @Param			limit	query		int		false	"Page size"									default(20)
// @Success		200		{object}	DishListResponse
// @Failure		400		{object}	ErrorResponse
// @Router			/v1/dishes [get]
func (app *application) listDishes(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()

	page, err := readInt(qs, "page", 1)
	if err != nil || page < 1 {
		app.badRequest(w, "page must be a positive integer")
		return
	}

	limit, err := readInt(qs, "limit", 20)
	if err != nil || limit < 1 {
		app.badRequest(w, "limit must be a positive integer")
		return
	}
	limit = min(limit, 100)

	fastingVal, fastingOk := readBool(qs, "fasting")
	if qs.Has("fasting") && !fastingOk {
		app.badRequest(w, "fasting must be true or false")
		return
	}

	sortVal, sortOk := readSort(qs, menu.SortFields, "name")
	if !sortOk {
		app.badRequest(w, "unknown sort: "+sortVal)
		return
	}

	q := menu.Query{Sort: sortVal}
	if qs.Has("fasting") {
		q.Fasting = &fastingVal
	}

	etag := app.dishes.ETag(q)
	w.Header().Set("Cache-Control", "public, max-age=60")
	w.Header().Set("ETag", etag)

	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	dishes, total, err := app.dishes.Page(q, page, limit)
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	pages := int(math.Ceil(float64(total) / float64(limit)))
	if pages == 0 {
		pages = 1
	}

	filtersMeta := map[string]any{}
	if q.Fasting != nil {
		filtersMeta["fasting"] = *q.Fasting
	}

	writeJSON(w, http.StatusOK, envelope{
		"data": dishes,
		"meta": map[string]any{
			"page":    page,
			"limit":   limit,
			"total":   total,
			"pages":   pages,
			"sort":    sortVal,
			"filters": filtersMeta,
		},
	})
}

// @Summary		Fetch single dish
// @Description	Fetch details of a specific dish by ID.
// @Tags			dishes
// @Produce		json
// @Param			id	path		string	true	"Dish ID"
// @Success		200	{object}	DishResponse
// @Failure		404	{object}	ErrorResponse
// @Router			/v1/dishes/{id} [get]
func (app *application) showDish(w http.ResponseWriter, r *http.Request) {
	id, err := readID(r)
	if err != nil {
		app.notFound(w, "dish not found")
		return
	}

	dish, err := app.dishes.ByID(id)
	switch {
	case errors.Is(err, menu.ErrNotFound):
		app.notFound(w, "dish not found")
	case err != nil:
		app.handleError(w, r, err)
	default:
		w.Header().Set("Cache-Control", "public, max-age=60")
		writeJSON(w, http.StatusOK, envelope{"data": dish})
	}
}
