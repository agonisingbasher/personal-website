package store

import (
 "errors"
 "sort"
 "sync"
 "time"
 "setlist/api/internal/models"
)

var ErrNotFound=errors.New("not found")
var ErrInvalid=errors.New("invalid input")
var ErrRateLimit=errors.New("vote rate limit")

type Store struct { mu sync.RWMutex; shows map[string]models.Show; votes map[string]time.Time; vibes map[string]int }
func New() *Store { return &Store{shows:map[string]models.Show{
 "aurora-001":{ID:"aurora-001",Artist:"Aurora de Vidro",City:"São Paulo",Date:"2026-12-18T20:00:00-03:00",Status:"confirmed",Genre:"Indie eletrônico",Songs:[]models.Song{{ID:"luzes",Title:"Luzes de Outra Cidade",Votes:18},{ID:"orbita",Title:"Órbita Lenta",Votes:12},{ID:"neon",Title:"Neon no Horizonte",Votes:9}}},
 "mare-002":{ID:"mare-002",Artist:"Maré Magnética",City:"Rio de Janeiro",Date:"2027-01-09T19:30:00-03:00",Status:"soon",Genre:"Rock alternativo",Songs:[]models.Song{{ID:"sinal",Title:"Sinal Aberto",Votes:14},{ID:"pulso",Title:"Pulso do Mar",Votes:7},{ID:"amanha",Title:"Amanhã Elétrico",Votes:5}}},
 "sol-003":{ID:"sol-003",Artist:"Sol de Papel",City:"Belo Horizonte",Date:"2027-02-14T20:00:00-03:00",Status:"confirmed",Genre:"MPB experimental",Songs:[]models.Song{{ID:"casa",Title:"Casa de Vento",Votes:11},{ID:"rua",Title:"Rua de Sol",Votes:8},{ID:"passos",Title:"Passos de Papel",Votes:6}}},
 },votes:map[string]time.Time{},vibes:map[string]int{"rock":0,"eletronico":0,"mpb":0,"indie":0}} }
func (s *Store) List() []models.Show { s.mu.RLock(); defer s.mu.RUnlock(); out:=make([]models.Show,0,len(s.shows)); for _,v:=range s.shows {v.Songs=nil;out=append(out,v)}; sort.Slice(out,func(i,j int)bool{return out[i].Date<out[j].Date});return out }
func (s *Store) Get(id string)(models.Show,bool){s.mu.RLock();defer s.mu.RUnlock(); v,ok:=s.shows[id];return v,ok}
func (s *Store) Vote(id,songID,ip string,now time.Time)(models.Show,error){s.mu.Lock();defer s.mu.Unlock(); v,ok:=s.shows[id];if !ok{return v,ErrNotFound};idx:=-1;for i,x:=range v.Songs{if x.ID==songID{idx=i;break}};if idx<0{return v,ErrInvalid};key:=id+"|"+ip;if now.Sub(s.votes[key])<10*time.Second{return v,ErrRateLimit};v.Songs[idx].Votes++;s.shows[id]=v;s.votes[key]=now;return v,nil}
func (s *Store) Checkin(id,vibe string)error{s.mu.Lock();defer s.mu.Unlock();if _,ok:=s.shows[id];!ok{return ErrNotFound};if _,ok:=s.vibes[vibe];!ok{return ErrInvalid};s.vibes[vibe]++;return nil}
func (s *Store) Stats()models.Stats{s.mu.RLock();defer s.mu.RUnlock();out:=models.Stats{Shows:make([]models.Show,0,len(s.shows)),Vibes:make([]models.VibeCount,0,len(s.vibes))};for _,v:=range s.shows{out.Shows=append(out.Shows,v)};for k,v:=range s.vibes{out.Vibes=append(out.Vibes,models.VibeCount{Vibe:k,Count:v})};sort.Slice(out.Shows,func(i,j int)bool{return out.Shows[i].ID<out.Shows[j].ID});sort.Slice(out.Vibes,func(i,j int)bool{return out.Vibes[i].Vibe<out.Vibes[j].Vibe});return out}
