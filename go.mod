module forgejo.romaine.life/romaine-life/preview

go 1.26.1

require forgejo.romaine.life/romaine-life/at-protocol v0.0.0

require (
	golang.org/x/sys v0.38.0 // indirect
	google.golang.org/protobuf v1.36.6 // indirect
)

// LOCAL ONLY (ATT-55): the world's language from at-protocol's att-55-ordos-names
// worktree; becomes its release tag when the join lands.
replace forgejo.romaine.life/romaine-life/at-protocol => ../../../../at-protocol/.claude/worktrees/att-55-ordos-names
