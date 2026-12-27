//go:build !windows && !devmock && !darwin

package library

func newGameStarter() gameStarter { return execStarter }
