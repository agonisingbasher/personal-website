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

type Store struct { mu sync.RWMutex; shows map[string]models.Show; votes map[string]time.Time; vibes map[string]int; timeline []models.VoteEvent; activity []models.Activity }
func New() *Store { return &Store{shows:map[string]models.Show{
 "aurora-001":{ID:"aurora-001",Artist:"Aurora de Vidro",City:"São Paulo",Date:"2026-12-18T20:00:00-03:00",Status:"confirmed",Genre:"Indie eletrônico",Songs:[]models.Song{{ID:"luzes",Title:"Luzes de Outra Cidade",Votes:18},{ID:"orbita",Title:"Órbita Lenta",Votes:12},{ID:"neon",Title:"Neon no Horizonte",Votes:9}}},
 "mare-002":{ID:"mare-002",Artist:"Maré Magnética",City:"Rio de Janeiro",Date:"2027-01-09T19:30:00-03:00",Status:"soon",Genre:"Rock alternativo",Songs:[]models.Song{{ID:"sinal",Title:"Sinal Aberto",Votes:14},{ID:"pulso",Title:"Pulso do Mar",Votes:7},{ID:"amanha",Title:"Amanhã Elétrico",Votes:5}}},
 "sol-003":{ID:"sol-003",Artist:"Sol de Papel",City:"Belo Horizonte",Date:"2027-02-14T20:00:00-03:00",Status:"confirmed",Genre:"MPB experimental",Songs:[]models.Song{{ID:"casa",Title:"Casa de Vento",Votes:11},{ID:"rua",Title:"Rua de Sol",Votes:8},{ID:"passos",Title:"Passos de Papel",Votes:6}}},
 "bruma-004":{ID:"bruma-004",Artist:"Bruma Solar",City:"Curitiba",Date:"2027-03-06T20:00:00-03:00",Status:"confirmed",Genre:"Indie",Songs:[]models.Song{{ID:"vento",Title:"Vento Violeta",Votes:13},{ID:"ponte",Title:"Ponte de Luz",Votes:8},{ID:"claro",Title:"Quase Claro",Votes:6}}},
 "pulso-005":{ID:"pulso-005",Artist:"Pulso de Cobre",City:"Recife",Date:"2027-03-20T21:00:00-03:00",Status:"soon",Genre:"Eletrônico",Songs:[]models.Song{{ID:"circuito",Title:"Circuito Aberto",Votes:19},{ID:"faísca",Title:"Faísca Azul",Votes:10},{ID:"noite",Title:"Noite Binária",Votes:7}}},
 "jardim-006":{ID:"jardim-006",Artist:"Jardim de Sal",City:"Salvador",Date:"2027-04-11T19:00:00-03:00",Status:"confirmed",Genre:"MPB",Songs:[]models.Song{{ID:"mar",Title:"Mar de Dentro",Votes:16},{ID:"tarde",Title:"Tarde de Vidro",Votes:9},{ID:"raiz",Title:"Raiz do Céu",Votes:7}}},
 "farol-007":{ID:"farol-007",Artist:"Farol Lunar",City:"Porto Alegre",Date:"2027-05-02T20:30:00-03:00",Status:"soon",Genre:"Rock",Songs:[]models.Song{{ID:"norte",Title:"Norte Invisível",Votes:12},{ID:"chão",Title:"Chão de Estrelas",Votes:11},{ID:"echo",Title:"Eco do Farol",Votes:8}}},
 "linha-008":{ID:"linha-008",Artist:"Linha de Fogo",City:"Brasília",Date:"2027-05-22T20:00:00-03:00",Status:"confirmed",Genre:"Alternativo",Songs:[]models.Song{{ID:"rota",Title:"Rota 08",Votes:15},{ID:"pulso8",Title:"Oito Pulsares",Votes:9},{ID:"leste",Title:"Leste em Chamas",Votes:6}}},
 },votes:map[string]time.Time{},vibes:map[string]int{"rock":0,"eletronico":0,"mpb":0,"indie":0}} }
func (s *Store) List() []models.Show { s.mu.RLock(); defer s.mu.RUnlock(); out:=make([]models.Show,0,len(s.shows)); for _,v:=range s.shows {v.Songs=nil;out=append(out,v)}; sort.Slice(out,func(i,j int)bool{return out[i].Date<out[j].Date});return out }
func (s *Store) ListFiltered(genre,city,status,order string) []models.Show {s.mu.RLock();defer s.mu.RUnlock();out:=make([]models.Show,0,len(s.shows));for _,v:=range s.shows{if genre!=""&&v.Genre!=genre||city!=""&&v.City!=city||status!=""&&v.Status!=status{continue};if order!="popular"{v.Songs=nil};out=append(out,v)};if order=="popular"{sort.Slice(out,func(i,j int)bool{count:=func(v models.Show)int{n:=0;for _,song:=range v.Songs{n+=song.Votes};return n};return count(out[i])>count(out[j])});for i:=range out{out[i].Songs=nil}}else{sort.Slice(out,func(i,j int)bool{return out[i].Date<out[j].Date})};return out}
func (s *Store) Get(id string)(models.Show,bool){s.mu.RLock();defer s.mu.RUnlock(); v,ok:=s.shows[id];return v,ok}
func (s *Store) Vote(id,songID,ip string,now time.Time)(models.Show,error){s.mu.Lock();defer s.mu.Unlock(); v,ok:=s.shows[id];if !ok{return v,ErrNotFound};idx:=-1;for i,x:=range v.Songs{if x.ID==songID{idx=i;break}};if idx<0{return v,ErrInvalid};key:=id+"|"+ip;if now.Sub(s.votes[key])<10*time.Second{return v,ErrRateLimit};v.Songs[idx].Votes++;s.shows[id]=v;s.votes[key]=now;s.timeline=append(s.timeline,models.VoteEvent{ShowID:id,SongID:songID,At:now.UTC().Format(time.RFC3339)});if len(s.timeline)>500{s.timeline=s.timeline[len(s.timeline)-500:]};return v,nil}
func (s *Store) Checkin(id,name,vibe string)error{s.mu.Lock();defer s.mu.Unlock();if _,ok:=s.shows[id];!ok{return ErrNotFound};if _,ok:=s.vibes[vibe];!ok{return ErrInvalid};s.vibes[vibe]++;s.activity=append(s.activity,models.Activity{ShowID:id,Name:name,Vibe:vibe,At:time.Now().UTC().Format(time.RFC3339)});if len(s.activity)>100{s.activity=s.activity[len(s.activity)-100:]};return nil}
func (s *Store) Ranking()[]models.RankingEntry{s.mu.RLock();defer s.mu.RUnlock();out:=[]models.RankingEntry{};for _,show:=range s.shows{for _,song:=range show.Songs{out=append(out,models.RankingEntry{ShowID:show.ID,Artist:show.Artist,SongID:song.ID,Title:song.Title,Votes:song.Votes})}};sort.Slice(out,func(i,j int)bool{return out[i].Votes>out[j].Votes});if len(out)>10{out=out[:10]};return out}
func (s *Store) Timeline(id string)([]models.VoteEvent,error){s.mu.RLock();defer s.mu.RUnlock();if _,ok:=s.shows[id];!ok{return nil,ErrNotFound};out:=[]models.VoteEvent{};cutoff:=time.Now().Add(-30*time.Minute);for _,event:=range s.timeline{at,_:=time.Parse(time.RFC3339,event.At);if event.ShowID==id&&at.After(cutoff){out=append(out,event)}};return out,nil}
func (s *Store) Activity()[]models.Activity{s.mu.RLock();defer s.mu.RUnlock();out:=make([]models.Activity,len(s.activity));copy(out,s.activity);return out}
func (s *Store) Stats()models.Stats{s.mu.RLock();defer s.mu.RUnlock();out:=models.Stats{Shows:make([]models.Show,0,len(s.shows)),Vibes:make([]models.VibeCount,0,len(s.vibes))};for _,v:=range s.shows{out.Shows=append(out.Shows,v)};for k,v:=range s.vibes{out.Vibes=append(out.Vibes,models.VibeCount{Vibe:k,Count:v})};sort.Slice(out.Shows,func(i,j int)bool{return out.Shows[i].ID<out.Shows[j].ID});sort.Slice(out.Vibes,func(i,j int)bool{return out.Vibes[i].Vibe<out.Vibes[j].Vibe});return out}
