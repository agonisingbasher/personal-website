package auth

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"setlist/api/internal/migrations"
	"setlist/api/internal/store"

	_ "github.com/jackc/pgx/v5/stdlib"
)

type captureMailer struct { verification chan string; reset chan string; change chan string }
func newCaptureMailer() *captureMailer { return &captureMailer{make(chan string,4),make(chan string,4),make(chan string,4)} }
func (m *captureMailer) SendVerification(_ context.Context,_ string,link string) error { m.verification<-link;return nil }
func (m *captureMailer) SendPasswordReset(_ context.Context,_ string,link string) error { m.reset<-link;return nil }
func (m *captureMailer) SendEmailChange(_ context.Context,_ string,link string) error { m.change<-link;return nil }

func TestRegisterVerifyLoginAndPasswordReset(t *testing.T) {
	dsn:=os.Getenv("TEST_DATABASE_URL");if dsn==""{t.Skip("set TEST_DATABASE_URL to run PostgreSQL authentication integration tests")}
	db,err:=sql.Open("pgx",dsn);if err!=nil{t.Fatal(err)};defer db.Close()
	ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second);defer cancel()
	if err=db.PingContext(ctx);err!=nil{t.Fatal(err)}
	if err=migrations.Apply(ctx,db);err!=nil{t.Fatal(err)}
	mailer:=newCaptureMailer();service:=New(store.New(db),mailer,"http://setlist.test")
	email:=fmt.Sprintf("auth-%d@example.test",time.Now().UnixNano())
	if err=service.Register(ctx,"Integration User",email);err!=nil{t.Fatal(err)}
	verifyLink:=receiveLink(t,mailer.verification);verifyURL,err:=url.Parse(verifyLink);if err!=nil{t.Fatal(err)}
	verifyToken:=verifyURL.Query().Get("token");if verifyToken==""{t.Fatal("verification token missing")}
	password:="a-valid-test-password-123"
	if err=service.VerifyEmail(ctx,verifyToken,password);err!=nil{t.Fatalf("verify email: %v",err)}
	_,cookie,session,err:=service.Login(ctx,strings.ToUpper(email),password,"");if err!=nil{t.Fatalf("login: %v",err)}
	if session.UserID==""||session.Role!="user"{t.Fatalf("unexpected auth session: %+v",session)}
	if _,_,_,err=service.Login(ctx,email,"incorrect-password-123","");err!=ErrInvalidCredentials{t.Fatalf("wrong password error=%v",err)}
	if err=service.RequestPasswordReset(ctx,email);err!=nil{t.Fatal(err)}
	resetLink:=receiveLink(t,mailer.reset);resetURL,err:=url.Parse(resetLink);if err!=nil{t.Fatal(err)}
	if err=service.ResetPassword(ctx,resetURL.Query().Get("token"),"another-valid-password-456");err!=nil{t.Fatalf("reset password: %v",err)}
	if _,err=service.CurrentSession(ctx,cookie);err==nil{t.Fatal("password reset should revoke prior session")}
	if _,_,_,err=service.Login(ctx,email,"another-valid-password-456","");err!=nil{t.Fatalf("login after reset: %v",err)}
}

func receiveLink(t *testing.T,ch <-chan string) string { t.Helper();select{case link:=<-ch:return link;case <-time.After(3*time.Second):t.Fatal("timed out waiting for email link");return ""} }

func TestEmailNormalizationAndPasswordRules(t *testing.T) {
	got,err:=NormalizeEmail("  Example.User@Example.test  ");if err!=nil||got!="example.user@example.test"{t.Fatalf("normalized=%q err=%v",got,err)}
	for _,bad:=range []string{"display <a@example.test>","bad\n@example.test","missing-at"}{if _,err=NormalizeEmail(bad);err==nil{t.Errorf("accepted invalid email %q",bad)}}
	if ValidatePassword("short") == nil { t.Fatal("accepted short password") }
}
