package models

import "encoding/json"

type Song struct {
	ID             string `json:"id"`
	Title          string `json:"title"`
	Votes          int    `json:"votes"`
	SimulatedVotes int    `json:"simulatedVotes"`
}

type Show struct {
	ID                   string `json:"id"`
	Artist               string `json:"artist"`
	City                 string `json:"city"`
	Date                 string `json:"date"`
	Status               string `json:"status"`
	Genre                string `json:"genre"`
	VotingStatus         string `json:"votingStatus"`
	MaxVotesPerUser      int    `json:"maxVotesPerUser"`
	AllowVoteChange      bool   `json:"allowVoteChange"`
	CheckinEnabled       bool   `json:"checkinEnabled"`
	CheckinVisibility    string `json:"checkinVisibility"`
	CheckinRetentionDays int    `json:"checkinRetentionDays"`
	CheckinCooldownSeconds int `json:"checkinCooldownSeconds"`
	Songs                []Song `json:"songs,omitempty"`
}

type VibeCount struct {
	Vibe  string `json:"vibe"`
	Count int    `json:"count"`
}

type Stats struct {
	Shows          []Show      `json:"shows"`
	Vibes          []VibeCount `json:"vibes"`
	RealVotes      int         `json:"realVotes"`
	SimulatedVotes int         `json:"simulatedVotes"`
}

type RankingEntry struct {
	ShowID         string `json:"showId"`
	Artist         string `json:"artist"`
	SongID         string `json:"songId"`
	Title          string `json:"title"`
	Votes          int    `json:"votes"`
	SimulatedVotes int    `json:"simulatedVotes"`
}

type Activity struct {
	ID        int64           `json:"id"`
	EventID   string          `json:"eventId"`
	Kind      string          `json:"type"`
	Source    string          `json:"source"`
	Payload   json.RawMessage `json:"payload"`
	CreatedAt string          `json:"createdAt"`
}

type VoteIdentity struct {
	SessionID string
	UserID    string
	ActorID   string
	Source    string
}

type EligibleSong struct {
	ShowID string `json:"showId"`
	SongID string `json:"songId"`
	Weight int    `json:"weight"`
}

type SimulatorConfig struct {
	Enabled            bool           `json:"enabled"`
	MinIntervalSeconds int            `json:"minIntervalSeconds"`
	MaxIntervalSeconds int            `json:"maxIntervalSeconds"`
	MaxVotesPerHour    int            `json:"maxVotesPerHour"`
	Eligible           []EligibleSong `json:"eligible"`
}

type AuthUser struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Email         string `json:"email"`
	Role          string `json:"role"`
	EmailVerified bool   `json:"emailVerified"`
}

type AuthSession struct {
	ID            string `json:"id"`
	UserID        string `json:"userId"`
	Name          string `json:"name"`
	Email         string `json:"email"`
	Role          string `json:"role"`
	EmailVerified bool   `json:"emailVerified"`
	CreatedAt     string `json:"createdAt"`
	LastUsedAt    string `json:"lastUsedAt"`
	ExpiresAt     string `json:"expiresAt"`
}

type SessionSummary struct {
	ID        string `json:"id"`
	CreatedAt string `json:"createdAt"`
	LastUsed  string `json:"lastUsedAt"`
	Current   bool   `json:"current"`
}

type AdminEventSettings struct {
	VotingStatus         string `json:"votingStatus"`
	MaxVotesPerUser      int    `json:"maxVotesPerUser"`
	AllowVoteChange      bool   `json:"allowVoteChange"`
	CheckinEnabled       bool   `json:"checkinEnabled"`
	CheckinVisibility    string `json:"checkinVisibility"`
	CheckinRetentionDays int    `json:"checkinRetentionDays"`
	CheckinCooldown      int    `json:"checkinCooldownSeconds"`
}
