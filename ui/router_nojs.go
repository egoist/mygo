//go:build !js

package ui

func getBrowserHistory() browserHistoryStore { return nil }
