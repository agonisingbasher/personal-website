package models

type Song struct { ID string `json:"id"`; Title string `json:"title"`; Votes int `json:"votes"` }
type Show struct { ID string `json:"id"`; Artist string `json:"artist"`; City string `json:"city"`; Date string `json:"date"`; Status string `json:"status"`; Genre string `json:"genre"`; Songs []Song `json:"songs,omitempty"` }
type VibeCount struct { Vibe string `json:"vibe"`; Count int `json:"count"` }
type Stats struct { Shows []Show `json:"shows"`; Vibes []VibeCount `json:"vibes"` }
