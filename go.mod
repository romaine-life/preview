module forgejo.romaine.life/romaine-life/preview

go 1.26.1

require forgejo.romaine.life/romaine-life/at-protocol v0.0.0

require google.golang.org/protobuf v1.36.6 // indirect

// LOCAL ONLY (ATT-55): the world's language from at-protocol's att-55-language-merged
// worktree; becomes its release tag when the join lands.
replace forgejo.romaine.life/romaine-life/at-protocol => ../../../../at-protocol/.claude/worktrees/att-55-language-merged
