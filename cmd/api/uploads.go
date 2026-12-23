package main

import (
	"io"
	"net/http"

	"github.com/mesud128/addis-eats-backend/internal/upload"
)

// @Summary Upload Dish Image
// @Description Uploads a dish image (JPEG, PNG, WebP). Restricted to restaurant accounts.
// @Tags dishes
// @Accept multipart/form-data
// @Produce json
// @Security bearerAuth
// @Param id path string true "Dish ID"
// @Param image formData file true "Image File (JPEG, PNG, WebP, max 5MB)"
// @Success 200 {object} DishResponse
// @Failure 400 {object} ErrorResponse
// @Failure 401 {object} ErrorResponse
// @Failure 403 {object} ErrorResponse
// @Failure 404 {object} ErrorResponse
// @Failure 422 {object} ValidationErrorResponse
// @Router /v1/dishes/{id}/image [post]
func (app *application) uploadDishImage(w http.ResponseWriter, r *http.Request) {
	// Verify caller identity and extract authentication claims
	claims, ok := authenticatedUserFrom(r)
	if !ok {
		app.invalidToken(w, r)
		return
	}

	id, err := readID(r)
	if err != nil {
		app.notFound(w, "dish not found")
		return
	}

	// Fetch target dish and enforce object-level ownership checks
	d, err := app.dishes.ByID(id)
	if err != nil {
		app.notFound(w, "dish not found")
		return
	}

	
	if !app.canModifyDish(claims, d) {
		app.notFound(w, "dish not found") // Return 404 to prevent ID enumeration
		return
	}

	// Request Capping: Refuse payloads larger than 5 MB before reading bytes
	r.Body = http.MaxBytesReader(w, r.Body, 5<<20)

	// Memory Budgeting: Parse multipart form with a 2 MB memory cap (larger streams spill to disk)
	if err := r.ParseMultipartForm(2 << 20); err != nil {
		app.badRequest(w, "invalid or oversized upload")
		return
	}

	// MANDATORY DEFER: Always clean up temporary multipart disk files upon completion
	defer r.MultipartForm.RemoveAll()

	file, _, err := r.FormFile("image")
	if err != nil {
		app.badRequest(w, "image field is required")
		return
	}
	defer file.Close()

	// Sniff content, validate dimensions, and generate key
	key, mimeType, vErr := upload.ValidateAndName(file)
	if vErr != nil {
		app.handleError(w, r, vErr)
		return
	}

	oldKey := d.ImageKey

	// Two-System Transaction Strategy: Write file to storage first
	if err := app.files.Save(r.Context(), key, file); err != nil {
		app.handleError(w, r, err)
		return
	}

	// Update database record to point to new storage key
	updatedDish, err := app.dishes.SetImage(id, key, mimeType)
	if err != nil {
		// Clean up newly uploaded file if database write fails to prevent orphaned files
		_ = app.files.Delete(r.Context(), key)
		app.handleError(w, r, err)
		return
	}

	// Delete replaced image file if updating an existing image
	if oldKey != "" {
		_ = app.files.Delete(r.Context(), oldKey)
	}

	writeJSON(w, http.StatusOK, envelope{"data": updatedDish})
}

// @Summary Serve Dish Image
// @Description Serves a dish image by dish ID.
// @Tags dishes
// @Produce image/jpeg,image/png,image/webp
// @Param id path string true "Dish ID"
// @Success 200 {file} binary
// @Failure 404 {object} ErrorResponse
// @Router /v1/dishes/{id}/image [get]
func (app *application) showDishImage(w http.ResponseWriter, r *http.Request) {
	// Look up image strictly by Dish ID rather than accepting client-supplied file paths
	id, err := readID(r)
	if err != nil {
		app.notFound(w, "image not found")
		return
	}

	d, err := app.dishes.ByID(id)
	if err != nil || d.ImageKey == "" {
		app.notFound(w, "image not found")
		return
	}

	f, err := app.files.Open(r.Context(), d.ImageKey)
	if err != nil {
		app.notFound(w, "image not found")
		return
	}
	defer f.Close()

	// Safe Serving Headers:
	// Content-Type set to verified MIME type stored during upload
	w.Header().Set("Content-Type", d.ImageType)
	// X-Content-Type-Options: nosniff prevents browsers from executing images as HTML/scripts
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Cache-Control: Allow browser caching for 24 hours
	w.Header().Set("Cache-Control", "public, max-age=86400")

	_, _ = io.Copy(w, f)
}