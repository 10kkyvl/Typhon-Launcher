//go:build !windows && !devmock && !darwin

package install

// workerProcessAlive: воркер существует только на Windows, поэтому здесь его
// никогда нет — ложь без ошибки, а не отказ, потому что вызывающие относятся
// к "не воркер" и "воркер мёртв" одинаково.
func workerProcessAlive(int, int64) (bool, error) {
	return false, nil
}

func ownStartTime() (int64, error) {
	return 0, nil
}
