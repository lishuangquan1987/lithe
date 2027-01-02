package main

const (
	GraphRowHeight    = 28
	LaneWidth         = 14
	GraphDisplayLanes = 8
)

// graphWidth is the width of the graph column in DIP. Lanes past the eighth
// are clamped to the last displayable column.
func graphWidth(maxLanes int) int {
	if maxLanes < 0 {
		maxLanes = 0
	}
	if maxLanes > GraphDisplayLanes {
		maxLanes = GraphDisplayLanes
	}
	return maxLanes*LaneWidth + 8
}

// layoutGraph maps topo-ordered commits (newest first) to lane rows. Each
// lane holds the hash of the next commit it is waiting for; color is derived
// from the lane index.
func layoutGraph(commits []Commit) ([]CommitRow, int) {
	return layoutGraphFromLanes(commits, nil)
}

// layoutGraphFromLanes is layoutGraph with a seeded lane state. Normal logs
// always start empty; seeding lets tests cover converging duplicate lanes.
func layoutGraphFromLanes(commits []Commit, lanes []string) ([]CommitRow, int) {
	rows := make([]CommitRow, 0, len(commits))
	lanes = append([]string(nil), lanes...)
	maxLanes := 0
	for _, commit := range commits {
		col := -1
		for i, waiting := range lanes {
			if waiting == commit.Hash {
				col = i
				break
			}
		}
		if col < 0 {
			for i, waiting := range lanes {
				if waiting == "" {
					col = i
					break
				}
			}
		}
		if col < 0 {
			col = len(lanes)
			lanes = append(lanes, "")
		}

		in := make([]LaneSlot, len(lanes))
		for i, waiting := range lanes {
			in[i] = LaneSlot{Hash: waiting, Color: uint8(i % 8)}
		}

		var edges []GraphEdge
		for i := range lanes {
			if lanes[i] != commit.Hash {
				continue
			}
			if i != col {
				edges = append(edges, GraphEdge{FromCol: i, ToCol: col, Kind: EdgeNodeIn})
			}
			lanes[i] = ""
		}

		parents := uniqueParents(commit.Parents)
		for pi, parent := range parents {
			j := -1
			for k, waiting := range lanes {
				if waiting == parent {
					j = k
					break
				}
			}
			if j >= 0 {
				edges = append(edges, GraphEdge{FromCol: col, ToCol: j, Kind: EdgeNodeOut})
				continue
			}
			if pi == 0 {
				lanes[col] = parent
				edges = append(edges, GraphEdge{FromCol: col, ToCol: col, Kind: EdgeNodeOut})
				continue
			}
			j = -1
			for k, waiting := range lanes {
				if waiting == "" {
					j = k
					break
				}
			}
			if j < 0 {
				j = len(lanes)
				lanes = append(lanes, "")
			}
			lanes[j] = parent
			edges = append(edges, GraphEdge{FromCol: col, ToCol: j, Kind: EdgeNodeOut})
		}

		out := make([]LaneSlot, len(lanes))
		for i, waiting := range lanes {
			out[i] = LaneSlot{Hash: waiting, Color: uint8(i % 8)}
		}
		in = trimEmptySlots(in)
		out = trimEmptySlots(out)

		overflow := col >= GraphDisplayLanes
		for i, slot := range in {
			if slot.Hash != "" && i >= GraphDisplayLanes {
				overflow = true
			}
		}
		for i, slot := range out {
			if slot.Hash != "" && i >= GraphDisplayLanes {
				overflow = true
			}
		}
		for _, edge := range edges {
			if edge.FromCol >= GraphDisplayLanes || edge.ToCol >= GraphDisplayLanes {
				overflow = true
			}
		}

		rows = append(rows, CommitRow{
			Commit:   commit,
			Lane:     col,
			In:       in,
			Out:      out,
			Edges:    edges,
			IsMerge:  len(parents) > 1,
			Overflow: overflow,
		})
		if width := max(len(in), len(out)); width > maxLanes {
			maxLanes = width
		}
	}
	return rows, maxLanes
}

func uniqueParents(parents []string) []string {
	if len(parents) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(parents))
	out := make([]string, 0, len(parents))
	for _, parent := range parents {
		if _, ok := seen[parent]; ok {
			continue
		}
		seen[parent] = struct{}{}
		out = append(out, parent)
	}
	return out
}

func trimEmptySlots(slots []LaneSlot) []LaneSlot {
	end := len(slots)
	for end > 0 && slots[end-1].Hash == "" {
		end--
	}
	return slots[:end]
}
