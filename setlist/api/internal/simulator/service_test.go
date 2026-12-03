package simulator

import (
	"math/rand"
	"testing"

	"setlist/api/internal/models"
)

func TestWeightedChoiceUsesEveryEligibleSong(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	items := []models.EligibleSong{{ShowID: "aurora-001", SongID: "luzes", Weight: 1}, {ShowID: "aurora-001", SongID: "orbita", Weight: 3}}
	counts := map[string]int{}
	for i := 0; i < 10000; i++ {
		counts[weightedChoice(rng, items).SongID]++
	}
	if counts["luzes"] < 1500 || counts["orbita"] < 6500 {
		t.Fatalf("weighted results too concentrated or incorrect: %+v", counts)
	}
}
