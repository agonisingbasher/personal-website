package models

type Song struct { ID string `json:"id"`; Title string `json:"title"`; Votes int `json:"votes"` }
type Show struct { ID string `json:"id"`; Artist string `json:"artist"`; City string `json:"city"`; Date string `json:"date"`; Status string `json:"status"`; Genre string `json:"genre"`; Songs []Song `json:"songs,omitempty"` }
type VibeCount struct { Vibe string `json:"vibe"`; Count int `json:"count"` }
type Stats struct { Shows []Show `json:"shows"`; Vibes []VibeCount `json:"vibes"` }
type RankingEntry struct { ShowID string `json:"showId"`; Artist string `json:"artist"`; SongID string `json:"songId"`; Title string `json:"title"`; Votes int `json:"votes"` }
type VoteEvent struct { ShowID string `json:"showId"`; SongID string `json:"songId"`; At string `json:"at"` }
type Activity struct { ShowID string `json:"showId"`; Name string `json:"name"`; Vibe string `json:"vibe"`; At string `json:"at"` }
