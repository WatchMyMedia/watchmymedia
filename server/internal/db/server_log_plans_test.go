package db

import (
	"strings"
	"testing"
)

// The kept log is written all the time and read while it is, so nothing
// here goes over all of its lines: they are found by id, or by an index
// that holds only the few asked for, on a database that has never been
// analyzed, as no server's is.
func TestServerLogQueriesUseIndexes(t *testing.T) {
	t.Parallel()
	conn, _ := openTest(t)
	slice := func(q, name string) string { return strings.ReplaceAll(q, "/*SLICE:"+name+"*/?", "1, 2") }
	for name, c := range map[string]struct {
		q string
		// uses is a step the plan must have.
		uses string
		// small are the scans of tables with a row or a few.
		small []string
	}{
		"NewestLogLine":            {q: newestLogLine, uses: "SEARCH log_lines"},
		"ListLogLinesAfter":        {q: listLogLinesAfter, uses: "SEARCH log_lines USING INTEGER PRIMARY KEY (rowid>?)"},
		"ListLogLinesBefore":       {q: listLogLinesBefore, uses: "SEARCH log_lines USING INTEGER PRIMARY KEY (rowid>? AND rowid<?)"},
		"ListLogLinesOfPartBefore": {q: listLogLinesOfPartBefore, uses: "SEARCH log_lines USING INDEX log_lines_part_idx (part=? AND rowid>? AND rowid<?)"},
		"ListUsualLogLinesBefore":  {q: listUsualLogLinesBefore, uses: "SEARCH log_lines USING INDEX log_lines_usual_idx (id>? AND id<?)"},
		"ListLogWarningsBefore":    {q: listLogWarningsBefore, uses: "SEARCH log_lines USING INDEX log_lines_warnings_idx (id>? AND id<?)"},
		"ListLogMarksBefore":       {q: listLogMarksBefore, uses: "SEARCH log_lines USING INDEX log_lines_marks_idx (id>? AND id<?)"},
		"ListLogLinesByID":         {q: slice(listLogLinesByID, "ids"), uses: "SEARCH log_lines USING INTEGER PRIMARY KEY (rowid=?)"},
		// These three stop at the first line that will do.
		"FirstLogLineSince":    {q: firstLogLineSince, uses: "SCAN l", small: []string{"SCAN l"}},
		"LastLogMark":          {q: lastLogMark, uses: "SCAN l USING INDEX log_lines_marks_idx", small: []string{"SCAN l USING INDEX log_lines_marks_idx"}},
		"FirstLogLineKept":     {q: firstLogLineKept, uses: "SEARCH l USING INDEX log_lines_limit_idx (depth=? AND near_mark=?)"},
		"KeepLogLinesNearMark": {q: keepLogLinesNearMark, uses: "SEARCH log_lines USING INTEGER PRIMARY KEY (rowid>?)"},
		"DeleteLogLinesBefore": {q: deleteLogLinesBefore, uses: "SEARCH l USING COVERING INDEX log_lines_limit_idx (depth=? AND near_mark=? AND rowid<?)"},
		// Once, when the server first deletes lines.
		"CountLogLines":  {q: countLogLines, uses: "SCAN log_lines USING COVERING INDEX log_lines_limit_idx", small: []string{"SCAN log_lines USING COVERING INDEX log_lines_limit_idx"}},
		"ForgetLogMarks": {q: forgetLogMarks, uses: "SEARCH l USING COVERING INDEX log_lines_limit_idx (depth=? AND near_mark=?)"},
		// Everybody's names, with each batch of lines.
		"ListLogNames":            {q: listLogNames, uses: "SEARCH s USING INDEX sqlite_autoindex_settings_1 (key=?)", small: []string{"SCAN u USING COVERING INDEX sqlite_autoindex_users_1", "SCAN w"}},
		"ListLogMachines":         {q: listLogMachines, small: []string{"SCAN log_machines"}}, // as the server starts
		"SawLogMachine":           {q: sawLogMachine},
		"PruneLogMachines":        {q: pruneLogMachines, small: []string{"SCAN log_machines"}},
		"DeleteLogKeyOfOtherRuns": {q: deleteLogKeyOfOtherRuns, small: []string{"SCAN log_key"}},
		"ListLogPlays":            {q: slice(listLogPlays, "plays"), uses: "SEARCH p USING INDEX"},
		"ListLogPeople":           {q: slice(listLogPeople, "ids"), uses: "SEARCH users USING INTEGER PRIMARY KEY (rowid=?)"},
		"LastLogRun":              {q: lastLogRun, small: []string{"SCAN log_runs"}},
		"LastEndedLogRun":         {q: lastEndedLogRun, small: []string{"SCAN log_runs"}},
		"ListLogFound":            {q: listLogFound, uses: "SEARCH log_found USING INDEX"},
		"CountLogFound":           {q: countLogFound, uses: "SEARCH log_found USING COVERING INDEX"},
		"GetLogKey":               {q: getLogKey, uses: "SEARCH k USING INTEGER PRIMARY KEY (rowid=?)"},
	} {
		plan := queryPlan(t, conn, name, c.q)
		all := strings.Join(plan, "\n  ")
		if !strings.Contains(all, c.uses) {
			t.Errorf("%s doesn't use %q:\n  %s", name, c.uses, all)
		}
		for _, step := range plan {
			allowed := step == "SCAN CONSTANT ROW"
			for _, s := range c.small {
				allowed = allowed || step == s
			}
			if strings.HasPrefix(step, "SCAN ") && !allowed || strings.Contains(step, "TEMP B-TREE") {
				t.Errorf("%s reads more than it needs:\n  %s", name, all)
				break
			}
		}
	}
}
