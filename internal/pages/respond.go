package pages

// What the write routes share: the same-origin guard, the body, the answers.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"

	"monitor/internal/mail"
)

func fail(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

// sameOrigin reports whether a write comes from the app's own page: it
// carries csrfHeader, and the browser's Sec-Fetch-Site and Origin, when sent,
// name this site.
func sameOrigin(r *http.Request) bool {
	if r.Header.Get(csrfHeader) != "1" {
		return false
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Host == "" || u.Host != r.Host {
			return false
		}
	}
	return true
}

// readBody reads a PUT body: JSON, at most maxBody bytes.
func readBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	if media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || media != "application/json" {
		fail(w, http.StatusUnsupportedMediaType, "Content-Type application/json olmalı.")
		return nil, false
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			fail(w, http.StatusRequestEntityTooLarge, "İstek gövdesi çok büyük.")
		} else {
			fail(w, http.StatusBadRequest, "İstek gövdesi okunamadı.")
		}
		return nil, false
	}
	return data, true
}

// saved answers a write: 204, or why it failed.
func saved(w http.ResponseWriter, what string, err error) bool {
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
		return true
	case errors.Is(err, errTooLarge):
		fail(w, http.StatusRequestEntityTooLarge, "Sayfa ayarları dosyası sınırı aşıyor.")
	case errors.Is(err, errTooMany):
		fail(w, http.StatusConflict, fmt.Sprintf("En çok %d ekran yayınlanabilir.", maxPublished))
	case errors.Is(err, errNotFound):
		fail(w, http.StatusNotFound, "Böyle bir yayınlanmış ekran yok.")
	case errors.Is(err, errNoShare):
		fail(w, http.StatusNotFound, "Böyle bir paylaşım bağlantısı yok.")
	case errors.Is(err, errShares):
		fail(w, http.StatusConflict, fmt.Sprintf("En çok %d paylaşım bağlantısı olabilir; önce birini iptal edin.", maxShares))
	case errors.Is(err, errEnvFile):
		fail(w, http.StatusConflict, "Düzenleme kapalı: bu ortamın paylaşım dosyası okunamadı.")
	default:
		log.Printf("pages: write %s: %v", what, err)
		fail(w, http.StatusInternalServerError, "Kaydedilemedi.")
	}
	return false
}

// mailSaved is saved for the mail routes: their own refusals, in Turkish.
func mailSaved(w http.ResponseWriter, what string, err error) bool {
	switch {
	case errors.Is(err, errInUse):
		fail(w, http.StatusConflict, "Şablon bir gönderimde kullanılıyor; önce gönderimi silin ya da değiştirin.")
	case errors.Is(err, errLimit):
		fail(w, http.StatusConflict, fmt.Sprintf("En çok %d şablon ve %d gönderim olabilir.", mail.MaxTemplates, mail.MaxSchedules))
	case errors.Is(err, errNotFound):
		fail(w, http.StatusNotFound, "Böyle bir şablon ya da gönderim yok.")
	case errors.Is(err, errNoEnv):
		fail(w, http.StatusBadRequest, noEnvOrHidden)
	case errors.Is(err, errKindTwice):
		fail(w, http.StatusBadRequest, kindTwice)
	case errors.Is(err, errKindInUse):
		fail(w, http.StatusConflict, "Şablonu kullanan bir gönderimde aynı bölüm aynı ortam için iki kez olurdu.")
	case errors.Is(err, errEnvInUse):
		fail(w, http.StatusConflict, "Şablonu kullanan bir gönderim var; gönderimler yalnız editörlere açık ya da bulunmayan bir ortamın verisini gönderemez.")
	case errors.Is(err, errTooLarge):
		fail(w, http.StatusRequestEntityTooLarge, "E-posta ayarları dosyası sınırı aşıyor.")
	default:
		return saved(w, what, err)
	}
	return false
}
