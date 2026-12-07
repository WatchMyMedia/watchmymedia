package db

import (
	"strings"
	"testing"
)

// Sending watched marks to Plex runs these on every mark made here and on
// every pass of the send worker. Each looks up the rows it needs by an
// index rather than reading every person's queue, watch state or the whole
// index of Plex items, on a database that has never been analyzed, as no
// server's is.
func TestPlexSendQueriesUseIndexes(t *testing.T) {
	t.Parallel()
	conn, _ := openTest(t)
	slice := func(q, name string) string { return strings.ReplaceAll(q, "/*SLICE:"+name+"*/?", "1, 2") }
	// Tables small by nature: one row per person or per linked library.
	small := map[string]bool{
		"SCAN plex_user_links":            true,
		"SCAN l":                          true,
		"SCAN plex_item_index_sections":   true,
		"SCAN plex_send_preferences":      true,
		"SCAN u":                          true,
		"SCAN users":                      true,
		"SCAN plex_connections":           true,
		"SCAN plex_library_links":         true,
		"SCAN plex_item_index_sections s": true,
		"SCAN CONSTANT ROW":               true,
	}
	for name, q := range map[string]string{
		"QueuePlexSend":                 queuePlexSend,
		"QueuePlexSendsForSeason":       queuePlexSendsForSeason,
		"QueuePlexSendsForShow":         queuePlexSendsForShow,
		"DropWaitingPlexSends":          slice(dropWaitingPlexSends, "item_ids"),
		"DropWaitingPlexSendsForSeason": dropWaitingPlexSendsForSeason,
		"DropWaitingPlexSendsForShow":   dropWaitingPlexSendsForShow,
		"NextDuePlexSend":               nextDuePlexSend,
		"NextExpiredPlexSend":           nextExpiredPlexSend,
		"LeasePlexSends":                leasePlexSends,
		"LeaseStalePlexSends":           leaseStalePlexSends,
		"ReleasePlexSendLeases":         releasePlexSendLeases,
		"MarkPlexSendsAttempted":        slice(markPlexSendsAttempted, "ids"),
		"GetPlexSendRow":                getPlexSendRow,
		"HasWaitingPlexSend":            hasWaitingPlexSend,
		"DeletePlexSend":                deletePlexSend,
		"WaitPlexSend":                  waitPlexSend,
		"FinishPlexSend":                finishPlexSend,
		"AddPlexSendCount":              addPlexSendCount,
		"GetPlexSendFacts":              getPlexSendFacts,
		"ListExpiredPlexSends":          listExpiredPlexSends,
		"DeleteFinishedPlexSends":       deleteFinishedPlexSends,
		"CountWaitingPlexSendsToDrop":   countWaitingPlexSendsToDrop,
		"DropWaitingPlexSendsFor":       dropWaitingPlexSendsFor,
		"ListPlexSendLinks":             listPlexSendLinks,
		"SetPlexSendSwitch":             setPlexSendSwitch,
		"CarryPlexSendSwitch":           carryPlexSendSwitch,
		"HasPlexSending":                hasPlexSending,
		"GetPlexSendPreference":         getPlexSendPreference,
		"SetPlexSendPreference":         setPlexSendPreference,
		"ListPlexUserSendLinks":         listPlexUserSendLinks,
		"CountPlexSendsByOutcome":       countPlexSendsByOutcome,
		"GetPlexSendCounts":             getPlexSendCounts,
		"ListPlexSendExamples":          listPlexSendExamples,
		"CountRetryablePlexSends":       countRetryablePlexSends,
		"RetryPlexSends":                retryPlexSends,
		"InsertPlexSendNow":             insertPlexSendNow,
		"ListLocalWatched":              listLocalWatched,
		"ListPlexIndexForItem":          listPlexIndexForItem,
		"ListPlexIndexSections":         listPlexIndexSections,
		"ListPlexIndexSection":          listPlexIndexSection,
		"UpsertPlexIndexEntry":          upsertPlexIndexEntry,
		"DeletePlexIndexEntry":          deletePlexIndexEntry,
		"SavePlexIndexSection":          savePlexIndexSection,
		"ClearPlexIndex":                clearPlexIndex,
		"ClearPlexIndexSections":        clearPlexIndexSections,
	} {
		plan := queryPlan(t, conn, name, q)
		for _, step := range plan {
			if strings.HasPrefix(step, "SCAN ") && !small[step] || strings.Contains(step, "TEMP B-TREE") && !strings.Contains(step, "GROUP BY") {
				t.Errorf("%s reads more than it needs:\n  %s", name, strings.Join(plan, "\n  "))
				break
			}
		}
	}
}
