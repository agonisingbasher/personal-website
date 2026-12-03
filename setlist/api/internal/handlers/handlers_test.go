package handlers
import("net/http";"net/http/httptest";"strings";"testing")
func TestVoteHandler(t *testing.T){a:=New();request:=func()*http.Request{req:=httptest.NewRequest("POST","/shows/aurora-001/vote",strings.NewReader(`{"songId":"luzes"}`));req.RemoteAddr="127.0.0.1:1234";return req};w:=httptest.NewRecorder();a.Router().ServeHTTP(w,request());if w.Code!=200{t.Fatalf("first vote: %d %s",w.Code,w.Body.String())};w=httptest.NewRecorder();a.Router().ServeHTTP(w,request());if w.Code!=429{t.Fatalf("rate limit: %d",w.Code)}}
