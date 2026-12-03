package handlers

import(
 "encoding/json"
 "errors"
 "fmt"
 "log"
 "io"
 "net"
 "net/http"
 "strings"
 "time"
 "setlist/api/internal/sse"
 "setlist/api/internal/store"
)
type API struct{Store *store.Store;Hub *sse.Hub}
func New()*API{return &API{Store:store.New(),Hub:sse.New()}}
func jsonResponse(w http.ResponseWriter,status int,v any){w.Header().Set("Content-Type","application/json; charset=utf-8");w.WriteHeader(status);_ = json.NewEncoder(w).Encode(v)}
func failure(w http.ResponseWriter,status int,msg string){jsonResponse(w,status,map[string]string{"error":msg})}
func decode(r *http.Request,v any)error{r.Body=http.MaxBytesReader(nil,r.Body,2048);d:=json.NewDecoder(r.Body);d.DisallowUnknownFields();if err:=d.Decode(v);err!=nil{return err};var extra any;if err:=d.Decode(&extra);err!=io.EOF{if err==nil{return errors.New("extra JSON")};return err};return nil}
func(a *API) Router()http.Handler{mux:=http.NewServeMux();mux.HandleFunc("GET /healthz",func(w http.ResponseWriter,r *http.Request){jsonResponse(w,200,map[string]string{"status":"ok"})});mux.HandleFunc("GET /shows",func(w http.ResponseWriter,r *http.Request){q:=r.URL.Query();jsonResponse(w,200,a.Store.ListFiltered(q.Get("genre"),q.Get("city"),q.Get("status"),q.Get("sort")))});mux.HandleFunc("GET /shows/{id}",func(w http.ResponseWriter,r *http.Request){v,ok:=a.Store.Get(r.PathValue("id"));if !ok{failure(w,404,"show not found");return};jsonResponse(w,200,v)});mux.HandleFunc("POST /shows/{id}/vote",a.vote);mux.HandleFunc("POST /shows/{id}/checkin",a.checkin);mux.HandleFunc("GET /shows/{id}/live",a.live);mux.HandleFunc("GET /shows/{id}/timeline",func(w http.ResponseWriter,r *http.Request){v,err:=a.Store.Timeline(r.PathValue("id"));if err!=nil{failure(w,404,"show not found");return};jsonResponse(w,200,v)});mux.HandleFunc("GET /ranking",func(w http.ResponseWriter,r *http.Request){jsonResponse(w,200,a.Store.Ranking())});mux.HandleFunc("GET /activity",func(w http.ResponseWriter,r *http.Request){jsonResponse(w,200,a.Store.Activity())});mux.HandleFunc("GET /stats",func(w http.ResponseWriter,r *http.Request){jsonResponse(w,200,a.Store.Stats())});return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.Header().Set("Access-Control-Allow-Origin","*");w.Header().Set("Access-Control-Allow-Methods","GET, POST, OPTIONS");w.Header().Set("Access-Control-Allow-Headers","Content-Type");if r.Method==http.MethodOptions{w.WriteHeader(204);return};log.Printf("%s %s",r.Method,r.URL.Path);mux.ServeHTTP(w,r)})}
func clientIP(r *http.Request)string{host,_,err:=net.SplitHostPort(r.RemoteAddr);if err==nil{return host};return r.RemoteAddr}
func(a *API)vote(w http.ResponseWriter,r *http.Request){var body struct{SongID string `json:"songId"`};if err:=decode(r,&body);err!=nil||strings.TrimSpace(body.SongID)==""{failure(w,400,"invalid songId");return};show,err:=a.Store.Vote(r.PathValue("id"),body.SongID,clientIP(r),time.Now());if err!=nil{switch err{case store.ErrNotFound:failure(w,404,"show not found");case store.ErrRateLimit:w.Header().Set("Retry-After","10");failure(w,429,"wait 10 seconds before voting again");default:failure(w,400,"song not found")};return};data,_:=json.Marshal(show);a.Hub.Publish(show.ID,data);jsonResponse(w,200,show)}
func(a *API)checkin(w http.ResponseWriter,r *http.Request){var body struct{Name string `json:"name"`;Vibe string `json:"vibe"`};if err:=decode(r,&body);err!=nil||len(strings.TrimSpace(body.Name))<2||len([]rune(body.Name))>60{failure(w,400,"invalid name");return};if err:=a.Store.Checkin(r.PathValue("id"),strings.TrimSpace(body.Name),body.Vibe);err!=nil{if err==store.ErrNotFound{failure(w,404,"show not found")}else{failure(w,400,"invalid vibe")};return};jsonResponse(w,201,map[string]string{"message":"check-in recorded"})}
func(a *API)live(w http.ResponseWriter,r *http.Request){id:=r.PathValue("id");show,ok:=a.Store.Get(id);if !ok{failure(w,404,"show not found");return};f,ok:=w.(http.Flusher);if !ok{failure(w,500,"stream unavailable");return};w.Header().Set("Content-Type","text/event-stream");w.Header().Set("Cache-Control","no-cache, no-transform");w.Header().Set("X-Accel-Buffering","no");ch,done:=a.Hub.Subscribe(id);defer done();send:=func(v any){b,_:=json.Marshal(v);fmt.Fprintf(w,"data: %s\n\n",b);f.Flush()};send(show);ticker:=time.NewTicker(20*time.Second);defer ticker.Stop();for{select{case b:=<-ch:fmt.Fprintf(w,"data: %s\n\n",b);f.Flush();case <-ticker.C:fmt.Fprint(w,": ping\n\n");f.Flush();case <-r.Context().Done():return}}}
