package main

import("context";"log";"net/http";"os";"os/signal";"syscall";"time";"setlist/api/internal/handlers")
func main(){srv:=&http.Server{Addr:":8080",Handler:handlers.New().Router(),ReadHeaderTimeout:5*time.Second};go func(){log.Printf("SETLIST API on :8080");if err:=srv.ListenAndServe();err!=nil&&err!=http.ErrServerClosed{log.Fatal(err)}}();ctx,stop:=signal.NotifyContext(context.Background(),os.Interrupt,syscall.SIGTERM);defer stop();<-ctx.Done();shutdown,cancel:=context.WithTimeout(context.Background(),10*time.Second);defer cancel();if err:=srv.Shutdown(shutdown);err!=nil{log.Print(err)}}
