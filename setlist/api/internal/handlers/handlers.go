package handlers

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"setlist/api/internal/auth"
	"setlist/api/internal/models"
	"setlist/api/internal/sse"
	"setlist/api/internal/store"
)

type API struct {
	Store        *store.Store
	Hub          *sse.Hub
	AdminToken   string
	CookieSecure bool
	PublicOrigin string
	Auth         *auth.Service
	SimulatorAllowed bool
}

func New(st *store.Store, hub *sse.Hub, adminToken string, cookieSecure bool, publicOrigin string) *API {
	return &API{Store: st, Hub: hub, AdminToken: adminToken, CookieSecure: cookieSecure, PublicOrigin: strings.TrimRight(publicOrigin, "/")}
}

func jsonResponse(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func failure(w http.ResponseWriter, status int, msg string) {
	jsonResponse(w, status, map[string]string{"error": msg})
}
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("extra JSON")
		}
		return err
	}
	return nil
}

func (a *API) Router() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := contextTimeout(r, 2*time.Second)
		defer cancel()
		if err := a.Store.DB.PingContext(ctx); err != nil {
			failure(w, 503, "database unavailable")
			return
		}
		jsonResponse(w, 200, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /shows", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		v, err := a.Store.ListFiltered(r.Context(), q.Get("genre"), q.Get("city"), q.Get("status"), q.Get("sort"))
		if err != nil {
			failure(w, 500, "could not load shows")
			return
		}
		jsonResponse(w, 200, v)
	})
	mux.HandleFunc("GET /shows/{id}", func(w http.ResponseWriter, r *http.Request) {
		v, err := a.Store.GetShow(r.Context(), r.PathValue("id"))
		if err != nil {
			storeError(w, err)
			return
		}
		jsonResponse(w, 200, v)
	})
	mux.HandleFunc("POST /shows/{id}/vote", a.vote)
	mux.HandleFunc("POST /shows/{id}/checkin", a.checkin)
	mux.HandleFunc("POST /auth/register", a.register)
	mux.HandleFunc("POST /auth/login", a.login)
	mux.HandleFunc("POST /auth/logout", a.logout)
	mux.HandleFunc("POST /auth/verify-email", a.verifyEmail)
	mux.HandleFunc("POST /auth/password/forgot", a.forgotPassword)
	mux.HandleFunc("POST /auth/password/reset", a.resetPassword)
	mux.HandleFunc("GET /auth/me", a.me)
	mux.HandleFunc("PATCH /auth/profile", a.profile)
	mux.HandleFunc("POST /auth/email/change", a.requestEmailChange)
	mux.HandleFunc("POST /auth/email/change/confirm", a.confirmEmailChange)
	mux.HandleFunc("GET /auth/sessions", a.sessions)
	mux.HandleFunc("DELETE /auth/sessions/{id}", a.revokeSession)
	mux.HandleFunc("GET /shows/{id}/live", a.live)
	mux.HandleFunc("GET /shows/{id}/timeline", func(w http.ResponseWriter, r *http.Request) {
		v, err := a.Store.Timeline(r.Context(), r.PathValue("id"))
		if err != nil {
			storeError(w, err)
			return
		}
		jsonResponse(w, 200, v)
	})
	mux.HandleFunc("GET /ranking", func(w http.ResponseWriter, r *http.Request) {
		v, err := a.Store.Ranking(r.Context())
		if err != nil {
			failure(w, 500, "could not load ranking")
			return
		}
		jsonResponse(w, 200, v)
	})
	mux.HandleFunc("GET /activity", func(w http.ResponseWriter, r *http.Request) {
		v, err := a.Store.Activity(r.Context())
		if err != nil {
			failure(w, 500, "could not load activity")
			return
		}
		jsonResponse(w, 200, v)
	})
	mux.HandleFunc("GET /activity/live", a.liveActivity)
	mux.HandleFunc("GET /stats", func(w http.ResponseWriter, r *http.Request) {
		v, err := a.Store.Stats(r.Context())
		if err != nil {
			failure(w, 500, "could not load statistics")
			return
		}
		jsonResponse(w, 200, v)
	})
	mux.HandleFunc("GET /admin/simulator", func(w http.ResponseWriter, r *http.Request) {
		if !a.authorized(w, r) {
			return
		}
		v, err := a.Store.SimulatorConfig(r.Context())
		if err != nil {
			failure(w, 500, "could not load simulator settings")
			return
		}
		jsonResponse(w, 200, v)
	})
	mux.HandleFunc("GET /admin/shows", a.adminShows)
	mux.HandleFunc("PATCH /admin/shows/{id}", a.updateAdminShow)
	mux.HandleFunc("PUT /admin/simulator", a.updateSimulator)
	mux.HandleFunc("DELETE /admin/simulator/votes", a.clearSimulated)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.TrimRight(r.Header.Get("Origin"), "/")
		if origin != "" && a.PublicOrigin != "" && origin == a.PublicOrigin {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Add("Vary", "Origin")
		}
		if r.Method == http.MethodOptions {
			if origin != "" && a.PublicOrigin != "" && origin != a.PublicOrigin {
				failure(w, 403, "origin not allowed")
				return
			}
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Last-Event-ID")
			w.WriteHeader(204)
			return
		}
		if origin != "" && a.PublicOrigin != "" && origin != a.PublicOrigin && r.Method != "GET" {
			failure(w, 403, "origin not allowed")
			return
		}
		if a.PublicOrigin != "" && r.Method != "GET" && r.Method != "HEAD" && r.Method != "OPTIONS" {
			if _, err := r.Cookie("setlist_session"); err == nil && (origin == "" || origin != a.PublicOrigin) {
				failure(w, 403, "origin required for cookie-authenticated requests")
				return
			}
		}
		log.Printf("%s %s", r.Method, r.URL.Path)
		mux.ServeHTTP(w, r)
	})
}

func contextTimeout(r *http.Request, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), d)
}

func (a *API) session(w http.ResponseWriter, r *http.Request) (string, bool) {
	var token string
	if c, err := r.Cookie("setlist_session"); err == nil {
		token = c.Value
	}
	id, value, created, err := a.Store.EnsureSession(r.Context(), token)
	if err != nil {
		log.Printf("create guest session: %v", err)
		failure(w, 503, "session service unavailable")
		return "", false
	}
	if created {
		a.setSessionCookie(w, value)
	}
	return id, true
}

func (a *API) setSessionCookie(w http.ResponseWriter, value string) {
	http.SetCookie(w, &http.Cookie{Name: "setlist_session", Value: value, Path: "/", Expires: time.Now().Add(30 * 24 * time.Hour), MaxAge: 30 * 24 * 60 * 60, HttpOnly: true, Secure: a.CookieSecure, SameSite: http.SameSiteLaxMode})
}

func (a *API) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: "setlist_session", Value: "", Path: "/", Expires: time.Unix(1, 0), MaxAge: -1, HttpOnly: true, Secure: a.CookieSecure, SameSite: http.SameSiteLaxMode})
}

func (a *API) voteIdentity(w http.ResponseWriter, r *http.Request) (models.VoteIdentity, bool) {
	var token string
	if c, err := r.Cookie("setlist_session"); err == nil {
		token = c.Value
	}
	if token != "" && a.Auth != nil {
		current, err := a.Auth.CurrentSession(r.Context(), token)
		if err == nil {
			return models.VoteIdentity{SessionID: current.ID, UserID: current.UserID, Source: "real"}, true
		}
	}
	id, ok := a.session(w, r)
	if !ok {
		return models.VoteIdentity{}, false
	}
	return models.VoteIdentity{SessionID: id, Source: "real"}, true
}

func (a *API) vote(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SongID string `json:"songId"`
	}
	if err := decode(w, r, &body); err != nil || strings.TrimSpace(body.SongID) == "" {
		failure(w, 400, "invalid songId")
		return
	}
	identity, ok := a.voteIdentity(w, r)
	if !ok {
		return
	}
	show, err := a.Store.CastVote(r.Context(), r.PathValue("id"), strings.TrimSpace(body.SongID), identity)
	if err != nil {
		storeError(w, err)
		return
	}
	jsonResponse(w, 200, show)
}

func (a *API) checkin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Vibe        string `json:"vibe"`
		DisplayName string `json:"displayName"`
		ShareName   bool   `json:"shareName"`
	}
	if err := decode(w, r, &body); err != nil {
		failure(w, 400, "invalid check-in")
		return
	}
	identity, ok := a.voteIdentity(w, r)
	if !ok {
		return
	}
	id, err := a.Store.Checkin(r.Context(), r.PathValue("id"), body.Vibe, body.DisplayName, body.ShareName, identity)
	if err != nil {
		storeError(w, err)
		return
	}
	jsonResponse(w, 201, map[string]string{"id": id, "message": "check-in recorded"})
}

func (a *API) register(w http.ResponseWriter, r *http.Request) {
	if a.Auth == nil {
		failure(w, 503, "authentication is not configured")
		return
	}
	var body struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	if err := decode(w, r, &body); err != nil {
		failure(w, 400, "invalid registration")
		return
	}
	if err := a.Auth.Register(r.Context(), body.Name, body.Email); err != nil {
		a.authError(w, err)
		return
	}
	jsonResponse(w, 202, map[string]string{"message": "If this address can receive a message, verification instructions will arrive shortly."})
}

func (a *API) login(w http.ResponseWriter, r *http.Request) {
	if a.Auth == nil {
		failure(w, 503, "authentication is not configured")
		return
	}
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := decode(w, r, &body); err != nil {
		failure(w, 400, "invalid login")
		return
	}
	oldToken := ""
	if cookie, err := r.Cookie("setlist_session"); err == nil {
		oldToken = cookie.Value
	}
	_, newToken, user, err := a.Auth.Login(r.Context(), body.Email, body.Password, oldToken)
	if err != nil {
		a.authError(w, err)
		return
	}
	a.setSessionCookie(w, newToken)
	jsonResponse(w, 200, map[string]any{"user": user})
}

func (a *API) logout(w http.ResponseWriter, r *http.Request) {
	if a.Auth == nil {
		a.clearSessionCookie(w)
		w.WriteHeader(204)
		return
	}
	if cookie, err := r.Cookie("setlist_session"); err == nil {
		if err = a.Auth.Logout(r.Context(), cookie.Value); err != nil {
			failure(w, 500, "could not close session")
			return
		}
	}
	a.clearSessionCookie(w)
	w.WriteHeader(204)
}

func (a *API) verifyEmail(w http.ResponseWriter, r *http.Request) {
	if a.Auth == nil {
		failure(w, 503, "authentication is not configured")
		return
	}
	var body struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := decode(w, r, &body); err != nil {
		failure(w, 400, "invalid verification request")
		return
	}
	if err := a.Auth.VerifyEmail(r.Context(), body.Token, body.Password); err != nil {
		a.authError(w, err)
		return
	}
	jsonResponse(w, 200, map[string]string{"message": "Email verified. You can now sign in."})
}

func (a *API) forgotPassword(w http.ResponseWriter, r *http.Request) {
	if a.Auth == nil {
		failure(w, 503, "authentication is not configured")
		return
	}
	var body struct{ Email string `json:"email"` }
	if err := decode(w, r, &body); err != nil {
		failure(w, 400, "invalid request")
		return
	}
	if err := a.Auth.RequestPasswordReset(r.Context(), body.Email); err != nil {
		a.authError(w, err)
		return
	}
	jsonResponse(w, 202, map[string]string{"message": "If an account can receive a message at that address, password reset instructions will arrive shortly."})
}

func (a *API) resetPassword(w http.ResponseWriter, r *http.Request) {
	if a.Auth == nil {
		failure(w, 503, "authentication is not configured")
		return
	}
	var body struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := decode(w, r, &body); err != nil {
		failure(w, 400, "invalid reset request")
		return
	}
	if err := a.Auth.ResetPassword(r.Context(), body.Token, body.Password); err != nil {
		a.authError(w, err)
		return
	}
	jsonResponse(w, 200, map[string]string{"message": "Password changed. Sign in again on your devices."})
}

func (a *API) me(w http.ResponseWriter, r *http.Request) {
	if a.Auth == nil {
		failure(w, 503, "authentication is not configured")
		return
	}
	cookie, err := r.Cookie("setlist_session")
	if err != nil {
		failure(w, 401, "sign in required")
		return
	}
	session, err := a.Auth.CurrentSession(r.Context(), cookie.Value)
	if err != nil || session.UserID == "" {
		failure(w, 401, "sign in required")
		return
	}
	jsonResponse(w, 200, map[string]any{"user": models.AuthUser{ID: session.UserID, Name: session.Name, Email: session.Email, Role: session.Role, EmailVerified: session.EmailVerified}})
}

func (a *API) profile(w http.ResponseWriter, r *http.Request) {
	if a.Auth == nil {
		failure(w, 503, "authentication is not configured")
		return
	}
	cookie, err := r.Cookie("setlist_session")
	if err != nil {
		failure(w, 401, "sign in required")
		return
	}
	var body struct{ Name string `json:"name"` }
	if err = decode(w, r, &body); err != nil {
		failure(w, 400, "invalid profile")
		return
	}
	user, err := a.Auth.UpdateProfile(r.Context(), cookie.Value, body.Name)
	if err != nil {
		a.authError(w, err)
		return
	}
	jsonResponse(w, 200, map[string]any{"user": user})
}

func (a *API) requestEmailChange(w http.ResponseWriter, r *http.Request) {
	if a.Auth == nil {
		failure(w, 503, "authentication is not configured")
		return
	}
	cookie, err := r.Cookie("setlist_session")
	if err != nil {
		failure(w, 401, "sign in required")
		return
	}
	var body struct{ Email string `json:"email"` }
	if err = decode(w, r, &body); err != nil {
		failure(w, 400, "invalid email change")
		return
	}
	if err = a.Auth.RequestEmailChange(r.Context(), cookie.Value, body.Email); err != nil {
		a.authError(w, err)
		return
	}
	jsonResponse(w, 202, map[string]string{"message": "If that address is available, confirmation instructions will arrive shortly."})
}

func (a *API) confirmEmailChange(w http.ResponseWriter, r *http.Request) {
	if a.Auth == nil {
		failure(w, 503, "authentication is not configured")
		return
	}
	var body struct{ Token string `json:"token"` }
	if err := decode(w, r, &body); err != nil {
		failure(w, 400, "invalid confirmation")
		return
	}
	if err := a.Auth.ConfirmEmailChange(r.Context(), body.Token); err != nil {
		a.authError(w, err)
		return
	}
	jsonResponse(w, 200, map[string]string{"message": "Email address updated."})
}

func (a *API) sessions(w http.ResponseWriter, r *http.Request) {
	if a.Auth == nil {
		failure(w, 503, "authentication is not configured")
		return
	}
	cookie, err := r.Cookie("setlist_session")
	if err != nil {
		failure(w, 401, "sign in required")
		return
	}
	current, sessions, err := a.Auth.Sessions(r.Context(), cookie.Value)
	if err != nil {
		failure(w, 401, "sign in required")
		return
	}
	jsonResponse(w, 200, map[string]any{"currentSessionId": current.ID, "sessions": sessions})
}

func (a *API) revokeSession(w http.ResponseWriter, r *http.Request) {
	if a.Auth == nil {
		failure(w, 503, "authentication is not configured")
		return
	}
	cookie, err := r.Cookie("setlist_session")
	if err != nil {
		failure(w, 401, "sign in required")
		return
	}
	current, err := a.Auth.CurrentSession(r.Context(), cookie.Value)
	if err != nil || current.UserID == "" {
		failure(w, 401, "sign in required")
		return
	}
	if err = a.Auth.RevokeSession(r.Context(), cookie.Value, r.PathValue("id")); err != nil {
		a.authError(w, err)
		return
	}
	if current.ID == r.PathValue("id") {
		a.clearSessionCookie(w)
	}
	w.WriteHeader(204)
}

func (a *API) authError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		failure(w, 401, "invalid email or password")
	case errors.Is(err, store.ErrAccountUnverified):
		failure(w, 401, "invalid email or password")
	case errors.Is(err, auth.ErrInvalidToken):
		failure(w, 400, "invalid or expired token")
	case errors.Is(err, auth.ErrRateLimited):
		w.Header().Set("Retry-After", "60")
		failure(w, 429, "too many attempts; try again later")
	case errors.Is(err, auth.ErrInvalidInput):
		failure(w, 400, "invalid authentication input")
	case errors.Is(err, auth.ErrUnavailable):
		failure(w, 503, "authentication email service unavailable")
	case errors.Is(err, store.ErrNotFound):
		failure(w, 404, "session not found")
	default:
		log.Printf("authentication request failed: %v", err)
		failure(w, 500, "authentication request failed")
	}
}

func (a *API) live(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("id")
	eventID, _, err := a.Store.Watermark(r.Context(), slug)
	if err != nil {
		storeError(w, err)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		failure(w, 500, "stream unavailable")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	client, unsubscribe := a.Hub.Subscribe(eventID)
	defer unsubscribe()
	eventID, watermark, show, err := a.Store.LiveSnapshot(r.Context(), slug)
	if err != nil {
		storeError(w, err)
		return
	}
	lastID, _ := strconv.ParseInt(r.Header.Get("Last-Event-ID"), 10, 64)
	if lastID < 0 {
		lastID = 0
	}
	write := func(v models.Activity) error {
		b, e := json.Marshal(v)
		if e != nil {
			return e
		}
		if v.ID > 0 {
			if _, e = fmt.Fprintf(w, "id: %d\n", v.ID); e != nil {
				return e
			}
		}
		if _, e = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", v.Kind, b); e != nil {
			return e
		}
		flusher.Flush()
		return nil
	}
	if lastID == 0 {
		snapshot, _ := json.Marshal(map[string]any{"show": show, "source": "snapshot"})
		if err = write(models.Activity{ID: watermark, EventID: eventID, Kind: "ranking.snapshot", Source: "snapshot", Payload: snapshot, CreatedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
			return
		}
		lastID = watermark
	} else {
		count, e := a.Store.CountActivityAfter(r.Context(), eventID, lastID)
		if e != nil {
			return
		}
		if count > 5000 {
			snapshot, _ := json.Marshal(map[string]any{"show": show, "source": "recovered"})
			if err = write(models.Activity{ID: watermark, EventID: eventID, Kind: "ranking.snapshot", Source: "recovered", Payload: snapshot, CreatedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
				return
			}
			lastID = watermark
		} else {
			for lastID < watermark {
				batch, e := a.Store.ActivityAfter(r.Context(), eventID, lastID, watermark, 500)
				if e != nil {
					return
				}
				if len(batch) == 0 {
					break
				}
				for _, item := range batch {
					if err = write(item); err != nil {
						return
					}
					lastID = item.ID
				}
				if len(batch) < 500 {
					break
				}
			}
			snapshot, _ := json.Marshal(map[string]any{"show": show, "source": "recovered"})
			if err = write(models.Activity{ID: watermark, EventID: eventID, Kind: "ranking.snapshot", Source: "recovered", Payload: snapshot, CreatedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
				return
			}
			lastID = watermark
		}
	}
	if lastID > watermark {
		lastID = watermark
	}
	poll := time.NewTicker(2 * time.Second)
	defer poll.Stop()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case _, open := <-client:
			if !open {
				return
			}
		case <-poll.C:
		case <-heartbeat.C:
			if _, err = fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
		_, high, e := a.Store.Watermark(r.Context(), slug)
		if e != nil {
			return
		}
		for lastID < high {
			batch, e := a.Store.ActivityAfter(r.Context(), eventID, lastID, high, 500)
			if e != nil {
				return
			}
			if len(batch) == 0 {
				break
			}
			for _, item := range batch {
				if err = write(item); err != nil {
					return
				}
				lastID = item.ID
			}
			if len(batch) < 500 {
				break
			}
		}
	}
}

func (a *API) liveActivity(w http.ResponseWriter,r *http.Request){
	flusher,ok:=w.(http.Flusher);if !ok{failure(w,500,"stream unavailable");return}
	w.Header().Set("Content-Type","text/event-stream");w.Header().Set("Cache-Control","no-cache, no-transform");w.Header().Set("Connection","keep-alive");w.Header().Set("X-Accel-Buffering","no")
	lastID,_:=strconv.ParseInt(r.Header.Get("Last-Event-ID"),10,64);if lastID<0{lastID=0}
	write:=func(id int64,event string,payload any)error{data,err:=json.Marshal(payload);if err!=nil{return err};if _,err=fmt.Fprintf(w,"id: %d\nevent: %s\ndata: %s\n\n",id,event,data);err!=nil{return err};flusher.Flush();return nil}
	snapshot:=func()error{stats,watermark,err:=a.Store.StatsSnapshot(r.Context());if err!=nil{return err};if err=write(watermark,"stats.snapshot",map[string]any{"stats":stats,"source":"snapshot"});err!=nil{return err};lastID=watermark;return nil}
	watermark,err:=a.Store.ActivityWatermark(r.Context());if err!=nil{return}
	if lastID==0||lastID>watermark{if err=snapshot();err!=nil{return}}else{
		count,e:=a.Store.CountActivityAfterAll(r.Context(),lastID);if e!=nil{return};if count>5000{if err=snapshot();err!=nil{return}}else{
			for lastID<watermark{batch,e:=a.Store.ActivityAfterAll(r.Context(),lastID,500);if e!=nil{return};if len(batch)==0{break};for _,item:=range batch{if err=write(item.ID,item.Kind,item);err!=nil{return};lastID=item.ID};if len(batch)<500{break}}
			if err=snapshot();err!=nil{return}
		}
	}
	poll:=time.NewTicker(2*time.Second);defer poll.Stop();heartbeat:=time.NewTicker(15*time.Second);defer heartbeat.Stop()
	for{select{case<-r.Context().Done():return;case<-heartbeat.C:if _,err=fmt.Fprint(w,": keepalive\n\n");err!=nil{return};flusher.Flush();case<-poll.C:
		count,e:=a.Store.CountActivityAfterAll(r.Context(),lastID);if e!=nil{return};if count>5000{if err=snapshot();err!=nil{return};continue}
		batch,e:=a.Store.ActivityAfterAll(r.Context(),lastID,500);if e!=nil{return};for _,item:=range batch{if err=write(item.ID,item.Kind,item);err!=nil{return};lastID=item.ID}
	}}
}

func (a *API) authorized(w http.ResponseWriter, r *http.Request) bool {
	got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if a.AdminToken != "" && len(got) == len(a.AdminToken) && subtle.ConstantTimeCompare([]byte(got), []byte(a.AdminToken)) == 1 {
		return true
	}
	if a.Auth != nil {
		if cookie, err := r.Cookie("setlist_session"); err == nil {
			if session, err := a.Auth.CurrentSession(r.Context(), cookie.Value); err == nil && (session.Role == "admin" || session.Role == "super_admin") {
				return true
			}
		}
	}
	failure(w, 403, "administrator access required")
	return false
}
func (a *API) updateSimulator(w http.ResponseWriter, r *http.Request) {
	if !a.authorized(w, r) {
		return
	}
	var c models.SimulatorConfig
	if err := decode(w, r, &c); err != nil {
		failure(w, 400, "invalid simulator configuration")
		return
	}
	if c.Enabled && !a.SimulatorAllowed {
		failure(w, 409, "simulator is disabled by server configuration")
		return
	}
	if err := a.Store.SaveSimulatorConfig(r.Context(), c); err != nil {
		if errors.Is(err, store.ErrInvalid) {
			failure(w, 400, "invalid simulator configuration")
		} else {
			failure(w, 500, "could not save simulator configuration")
		}
		return
	}
	jsonResponse(w, 200, c)
}
func (a *API) clearSimulated(w http.ResponseWriter, r *http.Request) {
	if !a.authorized(w, r) {
		return
	}
	n, err := a.Store.ClearSimulated(r.Context())
	if err != nil {
		failure(w, 500, "could not clear simulated records")
		return
	}
	jsonResponse(w, 200, map[string]int64{"deletedSimulatedVotes": n})
}

func (a *API) adminShows(w http.ResponseWriter, r *http.Request) {
	if !a.authorized(w, r) { return }
	shows, err := a.Store.ListFiltered(r.Context(), "", "", "", "date")
	if err != nil { failure(w, 500, "could not load event settings"); return }
	jsonResponse(w, 200, shows)
}

func (a *API) updateAdminShow(w http.ResponseWriter, r *http.Request) {
	if !a.authorized(w, r) { return }
	var settings models.AdminEventSettings
	if err := decode(w, r, &settings); err != nil { failure(w, 400, "invalid event settings"); return }
	show, err := a.Store.UpdateEventSettings(r.Context(), r.PathValue("id"), settings)
	if err != nil { storeError(w, err); return }
	jsonResponse(w, 200, show)
}

func storeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		failure(w, 404, "not found")
	case errors.Is(err, store.ErrRateLimit):
		w.Header().Set("Retry-After", "3600")
		failure(w, 429, "check-in cooldown is active")
	case errors.Is(err, store.ErrVoteLimit):
		failure(w, 409, "vote limit reached")
	case errors.Is(err, store.ErrSimulatorQuota):
		failure(w, 429, "simulator hourly limit reached")
	case errors.Is(err, store.ErrVoteClosed), errors.Is(err, store.ErrSimulatorDisabled):
		failure(w, 409, "voting or check-in is closed")
	case errors.Is(err, store.ErrInvalid):
		failure(w, 400, "invalid input")
	default:
		log.Printf("api request failed: %v", err)
		failure(w, 500, "internal server error")
	}
}
