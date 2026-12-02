//go:build !js

package main

func requestedLanguage() string { return "" }
func updateLanguageURL(string)  {}
func setPageLanguage(string)    {}
