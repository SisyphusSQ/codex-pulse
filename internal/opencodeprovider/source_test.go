package opencodeprovider

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func FuzzOpenCodeUsageIndependentOfCLIVersion(f *testing.F) {
	for _, version := range []string{"2.0.30", "2.4.5", "2.4.6", "2.5.0", "2.5.1", "nightly", ""} {
		f.Add(version)
	}
	f.Fuzz(checkOpenCodeWALUsage)
}

func checkOpenCodeWALUsage(t *testing.T, version string) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "source.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.ExecContext(ctx, `
		PRAGMA journal_mode=WAL;
		PRAGMA wal_autocheckpoint=0;
		CREATE TABLE session_v2 (id TEXT,version TEXT,fork_session_id TEXT,fork_boundary TEXT,
			tokens_input INT,tokens_output INT,tokens_reasoning INT,tokens_cache_read INT,tokens_cache_write INT);
		CREATE TABLE session_message (id TEXT,session_id TEXT,type TEXT,seq INT,time_created INT,time_updated INT,data TEXT);
		CREATE TABLE message (id TEXT PRIMARY KEY,session_id TEXT);
		INSERT INTO message VALUES ('migrated','parent');
		INSERT INTO session_v2 VALUES('parent','2.4.5',NULL,NULL,112,40,5,20,10),
		  ('child','2.4.5','parent','{"type":"through","messageID":"assistant"}',0,0,0,0,0),
		  ('before_child','2.4.5','parent','{"type":"before","messageID":"assistant"}',1,0,0,0,0),
		  ('compact_session','2.4.5',NULL,NULL,30,0,0,0,0);
		INSERT INTO session_message VALUES
		  ('assistant','parent','assistant',1,100,110,'{"time":{"created":100,"completed":110},"model":{"providerID":"cloud","id":"test"},"tokens":{"input":100,"output":40,"reasoning":5,"cache":{"read":20,"write":10}}}'),
		  ('zero','child','assistant',2,200,210,'{"time":{"created":200,"completed":210},"model":{"providerID":"test","id":"file:/private/example"},"tokens":{"input":0,"output":0,"reasoning":0,"cache":{"read":0,"write":0}}}'),
		  ('fork_1','child','assistant',1,100,110,'{"time":{"created":100,"completed":110},"tokens":{"input":100,"output":40,"reasoning":5,"cache":{"read":20,"write":10}}}'),
		  ('before_own','before_child','assistant',1,250,260,'{"time":{"created":250,"completed":260},"tokens":{"input":1,"output":0,"reasoning":0,"cache":{"read":0,"write":0}}}'),
		  ('compact','compact_session','compaction',1,500,510,'{"time":{"created":500},"tokens":{"input":14,"output":0,"reasoning":0,"cache":{"read":0,"write":0}}}'),
		  ('failed','parent','assistant',2,300,302,'{"time":{"created":300,"completed":302}}'),
		  ('migrated','parent','assistant',0,50,60,'{"time":{"created":50,"completed":60},"tokens":{"input":10,"output":0,"reasoning":0,"cache":{"read":0,"write":0}}}'),
		  ('running','parent','assistant',3,400,401,'{"time":{"created":400}}');
	`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE session_v2 SET version = ?", version); err != nil {
		t.Fatal(err)
	}
	facts, unassigned, authoritative, err := readSource(ctx, path, "source")
	if err != nil || !authoritative || unassigned != 28 || len(facts) != 6 {
		t.Fatalf("read = %#v, unassigned=%d authoritative=%t error=%v", facts, unassigned, authoritative, err)
	}
	for _, fact := range facts {
		switch fact.ID {
		case opaqueID("assistant"):
			if !fact.Known || fact.InputTokens() != 130 || fact.OutputTokens() != 45 || fact.TotalTokens() != 175 {
				t.Fatalf("incorrect five buckets: %#v", fact)
			}
		case opaqueID("zero"):
			if !fact.Known || fact.TotalTokens() != 0 {
				t.Fatalf("recorded zero became unknown: %#v", fact)
			}
			if fact.ModelID != "" || fact.ModelProvider != "" {
				t.Fatalf("model path reached the persisted fact: %#v", fact)
			}
		case opaqueID("failed"):
			if fact.Known {
				t.Fatalf("missing usage became known: %#v", fact)
			}
		case opaqueID("migrated"):
			if fact.Known {
				t.Fatalf("counted V1 import without reliable fork attribution: %#v", fact)
			}
		case opaqueID("before_own"):
			if !fact.Known || fact.TotalTokens() != 1 {
				t.Fatalf("fork before boundary lost its own operation: %#v", fact)
			}
		case opaqueID("compact"):
			if !fact.Known || fact.OccurredAtMS != 500 || fact.TotalTokens() != 14 {
				t.Fatalf("compaction lost recorded usage or its start: %#v", fact)
			}
		default:
			t.Fatalf("unexpected fact: %#v", fact)
		}
	}
	if _, err := db.ExecContext(ctx, `
		UPDATE session_message SET time_updated=600,data=json_set(data,'$.tokens.input',101) WHERE id='assistant';
		UPDATE session_v2 SET fork_boundary='{"type":"before","messageID":"unavailable"}' WHERE id='before_child';`); err != nil {
		t.Fatal(err)
	}
	facts, _, authoritative, err = readSource(ctx, path, "source")
	if err != nil || authoritative || len(facts) != 5 {
		t.Fatalf("missing fork boundary must preserve partial coverage: %#v, %t, %v", facts, authoritative, err)
	}
	for _, fact := range facts {
		if fact.ID == opaqueID("assistant") && (fact.TotalTokens() != 176 || fact.UpdatedAtMS != 600) {
			t.Fatalf("retry did not replace original operation: %#v", fact)
		}
	}
	if _, err := db.ExecContext(ctx, `
		UPDATE session_v2 SET fork_boundary='{"type":"before","messageID":"assistant"}' WHERE id='before_child';
		UPDATE session_message SET data=json_set(data,'$.tokens.input',-1) WHERE id='assistant';`); err != nil {
		t.Fatal(err)
	}
	facts, _, authoritative, err = readSource(ctx, path, "source")
	if err != nil || authoritative {
		t.Fatalf("invalid token bucket: authoritative=%t err=%v", authoritative, err)
	}
	for _, fact := range facts {
		if fact.ID == opaqueID("assistant") && fact.Known {
			t.Fatalf("invalid token bucket counted: %#v", fact)
		}
	}
}
