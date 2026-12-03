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

func TestWeightedChoiceWithCountsPreventsOneSongDomination(t *testing.T) {
	rng:=rand.New(rand.NewSource(19))
	items:=[]models.EligibleSong{{ShowID:"aurora-001",SongID:"luzes",Weight:10},{ShowID:"aurora-001",SongID:"orbita",Weight:1},{ShowID:"aurora-001",SongID:"neon",Weight:1}}
	counts:=map[string]int{}
	for i:=0;i<300;i++ { pick:=weightedChoiceWithCounts(rng,items,counts);counts[pick.ShowID+":"+pick.SongID]++ }
	if counts["aurora-001:luzes"]>=151 { t.Fatalf("one song dominated simulated votes: %+v",counts) }
	if counts["aurora-001:orbita"]==0||counts["aurora-001:neon"]==0 { t.Fatalf("weighted selection ignored eligible alternatives: %+v",counts) }
}
