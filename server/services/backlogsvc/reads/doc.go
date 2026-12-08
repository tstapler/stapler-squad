// Package reads holds the handlers that read backlog state for the UI: item, list,
// source, diff and cost queries, the WatchBacklogItems stream and the AC audit trail.
// BacklogService embeds them. A leaf: it never imports backlogsvc.
package reads
