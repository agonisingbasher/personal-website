package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"sync"
	"testing"

	"setlist/api/internal/models"
)

func verifiedUser(t *testing.T, s *Store) (string, string) {
	t.Helper()
	id, err := randomID()
	if err != nil { t.Fatal(err) }
	name := "Auth integration"
	email := fmt.Sprintf("%s@example.test", id)
	normalized := email
	verifyToken := fmt.Sprintf("verify-%s", id)
	verifyHash := sha256.Sum256([]byte(verifyToken))
	created, err := s.RegisterUser(context.Background(), name, email, normalized, verifyHash[:])
	if err != nil || !created { t.Fatalf("register pending user: created=%v err=%v", created, err) }
	passwordHash := "integration-test-password-hash"
	if err = s.VerifyEmailToken(context.Background(), verifyHash[:], []byte(passwordHash)); err != nil { t.Fatalf("verify: %v", err) }
	if err = s.VerifyEmailToken(context.Background(), verifyHash[:], []byte(passwordHash)); !errors.Is(err, ErrInvalid) { t.Fatalf("verification token reuse error=%v", err) }
	createdUser, err := s.FindAuthUser(context.Background(), normalized)
	if err != nil { t.Fatal(err) }
	return createdUser.ID, email
}

func TestVerifiedAccountCanCarryGuestVoteAcrossLogin(t *testing.T) {
	db, s := testDB(t)
	defer db.Close()
	ctx := context.Background()
	sessionID, guestToken, _, err := s.EnsureSession(ctx, "")
	if err != nil { t.Fatal(err) }
	if _, err = s.CastVote(ctx, "aurora-001", "luzes", models.VoteIdentity{SessionID:sessionID,Source:"real"}); err != nil { t.Fatal(err) }
	userID, _ := verifiedUser(t, s)
	newTokenHash := sha256.Sum256([]byte("new-auth-session-token-"+userID))
	oldTokenHash := sha256.Sum256([]byte(guestToken))
	if _, err = s.AuthenticateSession(ctx, userID, oldTokenHash[:], newTokenHash[:]); err != nil { t.Fatalf("attach account: %v", err) }
	var active, associated int
	if err = db.QueryRow(`SELECT count(*) FILTER(WHERE is_active),count(*) FILTER(WHERE user_id=$2) FROM votes WHERE event_id=(SELECT id FROM events WHERE slug='aurora-001') AND session_id=$1`, sessionID,userID).Scan(&active,&associated); err != nil { t.Fatal(err) }
	if active != 1 || associated != 1 { t.Fatalf("guest vote merge active=%d associated=%d",active,associated) }
	var history int
	if err = db.QueryRow(`SELECT count(*) FROM vote_history WHERE user_id=$1 AND action='merged'`,userID).Scan(&history); err != nil || history != 1 { t.Fatalf("merge history=%d err=%v",history,err) }
}

func TestAccountMergeDeactivatesExcessVoteAndPublishesNewRanking(t *testing.T) {
	db,s:=testDB(t);defer db.Close();ctx:=context.Background()
	userID,_:=verifiedUser(t,s)
	accountToken:=sha256.Sum256([]byte("account-vote-session-"+userID))
	accountSession,err:=s.AuthenticateSession(ctx,userID,nil,accountToken[:]);if err!=nil{t.Fatal(err)}
	if _,err=s.CastVote(ctx,"aurora-001","luzes",models.VoteIdentity{SessionID:accountSession.ID,UserID:userID,Source:"real"});err!=nil{t.Fatal(err)}
	guestSession,guestToken,_,err:=s.EnsureSession(ctx,"");if err!=nil{t.Fatal(err)}
	if _,err=s.CastVote(ctx,"aurora-001","orbita",models.VoteIdentity{SessionID:guestSession,Source:"real"});err!=nil{t.Fatal(err)}
	newToken:=sha256.Sum256([]byte("merged-token-"+userID))
	oldToken:=sha256.Sum256([]byte(guestToken))
	if _,err=s.AuthenticateSession(ctx,userID,oldToken[:],newToken[:]);err!=nil{t.Fatal(err)}
	var active,deactivated,outbox int
	if err=db.QueryRow(`SELECT count(*) FILTER(WHERE is_active),count(*) FILTER(WHERE NOT is_active) FROM votes WHERE event_id=(SELECT id FROM events WHERE slug='aurora-001') AND (user_id=$1 OR session_id=$2)`,userID,guestSession).Scan(&active,&deactivated);err!=nil{t.Fatal(err)}
	if active!=1||deactivated!=1{t.Fatalf("after merge active=%d deactivated=%d",active,deactivated)}
	if err=db.QueryRow(`SELECT count(*) FROM outbox_events o JOIN event_activity a ON a.id=o.activity_id WHERE a.event_id=(SELECT id FROM events WHERE slug='aurora-001') AND a.kind='vote.changed' AND a.payload->>'reason'='account_merge'`).Scan(&outbox);err!=nil{t.Fatal(err)}
	if outbox!=1{t.Fatalf("account merge ranking notifications=%d want one",outbox)}
}

func TestAuthenticatedVoteLimitAcrossConcurrentSessions(t *testing.T) {
	db, s := testDB(t)
	defer db.Close()
	ctx := context.Background()
	userID, _ := verifiedUser(t,s)
	var err error
	sessions := make([]models.AuthSession, 12)
	for i := range sessions {
		tokenHash := sha256.Sum256([]byte(fmt.Sprintf("parallel-session-%d-%s",i,userID)))
		sessions[i], err = s.AuthenticateSession(ctx,userID,nil,tokenHash[:])
		if err != nil { t.Fatal(err) }
	}
	songs := []string{"luzes","orbita","neon"}
	var wg sync.WaitGroup
	var mu sync.Mutex
	limited, unexpected := 0, []error{}
	for i,session := range sessions {
		wg.Add(1)
		go func(i int, session models.AuthSession) {
			defer wg.Done()
			_, voteErr := s.CastVote(ctx,"aurora-001",songs[i%len(songs)],models.VoteIdentity{SessionID:session.ID,UserID:userID,Source:"real"})
			mu.Lock();defer mu.Unlock()
			if errors.Is(voteErr,ErrVoteLimit) { limited++ } else if voteErr != nil { unexpected=append(unexpected,voteErr) }
		}(i,session)
	}
	wg.Wait()
	if len(unexpected)>0 { t.Fatalf("unexpected vote errors: %v",unexpected) }
	var active int
	if err=db.QueryRow(`SELECT count(*) FROM votes WHERE user_id=$1 AND event_id=(SELECT id FROM events WHERE slug='aurora-001') AND source='real' AND is_active`,userID).Scan(&active);err!=nil{t.Fatal(err)}
	if active!=1 || limited==0 { t.Fatalf("active votes=%d rejected=%d; want one active and concurrent rejections",active,limited) }
}

func TestAuthenticatedCheckinUniquePerUser(t *testing.T) {
	db,s:=testDB(t);defer db.Close();ctx:=context.Background()
	userID,_:=verifiedUser(t,s)
	tokenHash:=sha256.Sum256([]byte("checkin-session-"+userID))
	session,err:=s.AuthenticateSession(ctx,userID,nil,tokenHash[:]);if err!=nil{t.Fatal(err)}
	identity:=models.VoteIdentity{SessionID:session.ID,UserID:userID,Source:"real"}
	if _,err=s.Checkin(ctx,"aurora-001","rock","",false,identity);err!=nil{t.Fatal(err)}
	if _,err=s.Checkin(ctx,"aurora-001","mpb","",false,identity);!errors.Is(err,ErrRateLimit){t.Fatalf("repeat authenticated check-in error=%v",err)}
	var count int
	if err=db.QueryRow(`SELECT count(*) FROM checkins WHERE user_id=$1`,userID).Scan(&count);err!=nil{t.Fatal(err)}
	if count!=1{t.Fatalf("check-ins=%d want one",count)}
}

func TestConcurrentCheckinsCannotBypassCooldown(t *testing.T) {
	db,s:=testDB(t);defer db.Close();ctx:=context.Background()
	sessionID,_,_,err:=s.EnsureSession(ctx,"");if err!=nil{t.Fatal(err)}
	identity:=models.VoteIdentity{SessionID:sessionID,Source:"real"}
	var wg sync.WaitGroup;var mu sync.Mutex;created,limited:=0,0;unexpected:=[]error{}
	for i:=0;i<16;i++{wg.Add(1);go func(){defer wg.Done();_,checkinErr:=s.Checkin(ctx,"aurora-001","rock","",false,identity);mu.Lock();defer mu.Unlock();if checkinErr==nil{created++}else if errors.Is(checkinErr,ErrRateLimit){limited++}else{unexpected=append(unexpected,checkinErr)}}()}
	wg.Wait()
	if len(unexpected)>0{t.Fatalf("unexpected check-in errors: %v",unexpected)}
	if created!=1||limited!=15{t.Fatalf("concurrent check-ins created=%d limited=%d",created,limited)}
}

func TestAdminEventRulesPersistAndPublishAfterCommit(t *testing.T) {
	db,s:=testDB(t);defer db.Close();ctx:=context.Background()
	original,err:=s.GetShow(ctx,"aurora-001");if err!=nil{t.Fatal(err)}
	defer func(){_,_=s.UpdateEventSettings(context.Background(),"aurora-001",models.AdminEventSettings{VotingStatus:original.VotingStatus,MaxVotesPerUser:original.MaxVotesPerUser,AllowVoteChange:original.AllowVoteChange,CheckinEnabled:original.CheckinEnabled,CheckinVisibility:original.CheckinVisibility,CheckinRetentionDays:original.CheckinRetentionDays,CheckinCooldown:original.CheckinCooldownSeconds})}()
	settings:=models.AdminEventSettings{VotingStatus:"paused",MaxVotesPerUser:4,AllowVoteChange:true,CheckinEnabled:false,CheckinVisibility:"public",CheckinRetentionDays:14,CheckinCooldown:120}
	updated,err:=s.UpdateEventSettings(ctx,"aurora-001",settings);if err!=nil{t.Fatal(err)}
	if updated.VotingStatus!="paused"||updated.MaxVotesPerUser!=4||!updated.AllowVoteChange||updated.CheckinEnabled||updated.CheckinCooldownSeconds!=120{t.Fatalf("unexpected event settings: %+v",updated)}
	var activity,outbox int
	if err=db.QueryRow(`SELECT count(*) FROM event_activity WHERE kind='event.updated' AND event_id=(SELECT id FROM events WHERE slug='aurora-001')`).Scan(&activity);err!=nil{t.Fatal(err)}
	if err=db.QueryRow(`SELECT count(*) FROM outbox_events o JOIN event_activity a ON a.id=o.activity_id WHERE a.kind='event.updated' AND a.event_id=(SELECT id FROM events WHERE slug='aurora-001')`).Scan(&outbox);err!=nil{t.Fatal(err)}
	if activity==0||outbox!=activity{t.Fatalf("settings activity=%d outbox=%d",activity,outbox)}
	settings.MaxVotesPerUser=0
	if _,err=s.UpdateEventSettings(ctx,"aurora-001",settings);!errors.Is(err,ErrInvalid){t.Fatalf("invalid setting error=%v",err)}
}
