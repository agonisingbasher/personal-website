package store
import("sync";"testing";"time")
func TestConcurrentVotes(t *testing.T){s:=New();var wg sync.WaitGroup;for i:=0;i<50;i++{wg.Add(1);go func(i int){defer wg.Done();ip:=string(rune(1000+i));if _,err:=s.Vote("aurora-001","luzes",ip,time.Now());err!=nil{t.Error(err)}}(i)};wg.Wait();v,_:=s.Get("aurora-001");if v.Songs[0].Votes!=68{t.Fatalf("got %d votes",v.Songs[0].Votes)}}
