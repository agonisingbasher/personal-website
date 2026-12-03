package simulator

import (
	"context"
	"errors"
	"log"
	"math/rand"
	"time"

	"setlist/api/internal/models"
	"setlist/api/internal/store"
)

type Service struct {
	store   *store.Store
	allowed bool
	random  *rand.Rand
}

func New(st *store.Store, explicitlyEnabled bool) *Service {
	return &Service{store: st, allowed: explicitlyEnabled, random: rand.New(rand.NewSource(time.Now().UnixNano()))}
}

// Run is disabled unless SIMULATOR_ENABLED was explicitly set by the operator.
// Persistent settings can then pause it or change its schedule without a restart.
func (s *Service) Run(ctx context.Context) {
	for ctx.Err() == nil {
		if !s.allowed {
			sleep(ctx, 5*time.Second)
			continue
		}
		config, err := s.store.SimulatorConfig(ctx)
		if err != nil {
			log.Printf("simulator settings: %v", err)
			sleep(ctx, 5*time.Second)
			continue
		}
		if !config.Enabled || len(config.Eligible) == 0 {
			sleep(ctx, 5*time.Second)
			continue
		}
		count, err := s.store.SimulatedCountSince(ctx, time.Now().Add(-time.Hour))
		if err != nil {
			log.Printf("simulator quota: %v", err)
			sleep(ctx, 5*time.Second)
			continue
		}
		if count >= config.MaxVotesPerHour {
			sleep(ctx, 20*time.Second)
			continue
		}
		actors, err := s.store.SimulatorActors(ctx)
		if err != nil || len(actors) == 0 {
			if err != nil {
				log.Printf("simulator actors: %v", err)
			}
			sleep(ctx, 5*time.Second)
			continue
		}
		eligible := weightedChoice(s.random, config.Eligible)
		actor := actors[s.random.Intn(len(actors))]
		_, err = s.store.CastVote(ctx, eligible.ShowID, eligible.SongID, models.VoteIdentity{ActorID: actor, Source: "simulated"})
		if err != nil && !errors.Is(err, store.ErrVoteLimit) && !errors.Is(err, store.ErrVoteClosed) && !errors.Is(err, store.ErrSimulatorDisabled) && !errors.Is(err, store.ErrSimulatorQuota) && !errors.Is(err, store.ErrInvalid) && !errors.Is(err, store.ErrNotFound) {
			log.Printf("simulator vote: %v", err)
		}
		delay := config.MinIntervalSeconds
		if config.MaxIntervalSeconds > config.MinIntervalSeconds {
			delay += s.random.Intn(config.MaxIntervalSeconds - config.MinIntervalSeconds + 1)
		}
		sleep(ctx, time.Duration(delay)*time.Second)
	}
}

func weightedChoice(r *rand.Rand, items []models.EligibleSong) models.EligibleSong {
	total := 0
	for _, v := range items {
		total += v.Weight
	}
	n := r.Intn(total)
	for _, v := range items {
		n -= v.Weight
		if n < 0 {
			return v
		}
	}
	return items[len(items)-1]
}
func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
