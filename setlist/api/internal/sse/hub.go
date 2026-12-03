package sse

import "sync"

type Hub struct { mu sync.Mutex; clients map[string]map[chan []byte]struct{} }
func New()*Hub{return &Hub{clients:map[string]map[chan []byte]struct{}{}}}
func(h *Hub) Subscribe(id string)(<-chan []byte,func()){ch:=make(chan []byte,8);h.mu.Lock();if h.clients[id]==nil{h.clients[id]=map[chan []byte]struct{}{}};h.clients[id][ch]=struct{}{};h.mu.Unlock();return ch,func(){h.mu.Lock();delete(h.clients[id],ch);close(ch);h.mu.Unlock()}}
func(h *Hub) Publish(id string,data []byte){h.mu.Lock();defer h.mu.Unlock();for ch:=range h.clients[id]{select{case ch<-data:default:}}}
