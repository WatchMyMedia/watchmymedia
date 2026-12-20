package workers

// UpdateTo is the version the worker in dir last said to update to, as
// update.json names it: "" for none, which is also what a worker with
// automatic updates off leaves. An app's installer, run as the same
// account, installs no other.
func UpdateTo(dir string) string {
	if !loadAutoUpdate(dir) {
		return ""
	}
	return loadUpdate(dir)
}
