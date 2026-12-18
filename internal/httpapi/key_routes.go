package httpapi

import (
	"errors"
	"net/http"

	"github.com/niclas3332/wavehouse/internal/auth"
)

// API keys for apps like Home Assistant. Only a login session manages them;
// a request that comes with a key gets KEY_NOT_ALLOWED.

func (a *API) registerKeys() {
	rt := a.Router
	rt.Handle("GET /api/v1/me/keys", Logged, func(w http.ResponseWriter, r *http.Request) error {
		if err := sessionOnly(r); err != nil {
			return err
		}
		list, err := a.Auth.Keys(r.Context(), Me(r).ID)
		if err != nil {
			return err
		}
		return OK(w, list)
	})
	rt.Handle("POST /api/v1/me/keys", Logged, func(w http.ResponseWriter, r *http.Request) error {
		if err := sessionOnly(r); err != nil {
			return err
		}
		var body struct {
			Name string `json:"name"`
		}
		if err := DecodeJSON(r, &body); err != nil {
			return err
		}
		k, token, err := a.Auth.CreateKey(r.Context(), Me(r).ID, body.Name)
		switch {
		case errors.Is(err, auth.ErrKeyName):
			return BadRequest("%s", err.Error())
		case errors.Is(err, auth.ErrTooManyKeys):
			return Errorf(http.StatusConflict, "TOO_MANY_KEYS", "at most %d keys", auth.MaxKeys)
		case err != nil:
			return err
		}
		WriteJSON(w, http.StatusCreated, struct {
			auth.Key
			Token string `json:"token"`
		}{k, token})
		return nil
	})
	rt.Handle("DELETE /api/v1/me/keys/{id}", Logged, func(w http.ResponseWriter, r *http.Request) error {
		if err := sessionOnly(r); err != nil {
			return err
		}
		if err := a.Auth.DeleteKey(r.Context(), Me(r).ID, r.PathValue("id")); err != nil {
			return err
		}
		return NoContent(w)
	})
}

// sessionOnly refuses a request that came with an API key.
func sessionOnly(r *http.Request) error {
	if Me(r).ViaKey {
		return Errorf(http.StatusForbidden, "KEY_NOT_ALLOWED", "an API key cannot do this")
	}
	return nil
}
