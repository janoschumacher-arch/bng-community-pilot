package main

import "bngpilot/pc-helper/internal/library"

// Only data associated with the already configured installation is exposed.
// A caller selects a named team or a local level, never an arbitrary path.
func (b *Bridge) localLibrary() library.Store {
	return library.Store{StateDir: b.stateDir, GameFolder: b.controller.Snapshot().Config.GameFolder}
}

func (b *Bridge) Library() library.View { return b.localLibrary().Read() }
func (b *Bridge) LibraryTeam(team library.Team, action string) library.View {
	return b.localLibrary().Team(team, action)
}
func (b *Bridge) LibraryMap(name string) library.Level { return b.localLibrary().Map(name) }
func (b *Bridge) LibrarySaveMap(level library.Level) library.View {
	return b.localLibrary().SaveMap(level)
}
func (b *Bridge) LibraryDeleteMap(name, revision string) library.View {
	return b.localLibrary().DeleteMap(name, revision)
}
func (b *Bridge) LibraryRestoreMap(name, revision string) library.View {
	return b.localLibrary().RestoreMap(name, revision)
}
func (b *Bridge) LibraryRules() library.RuleView { return b.localLibrary().Rules() }
func (b *Bridge) LibraryRestoreRules(revision string) library.RuleView {
	return b.localLibrary().RestoreRules(revision)
}
func (b *Bridge) LibrarySaveRule(rule library.Rule) library.RuleView {
	return b.localLibrary().SaveRule(rule)
}
func (b *Bridge) LibraryDeleteRule(name, revision string) library.RuleView {
	return b.localLibrary().DeleteRule(name, revision)
}
