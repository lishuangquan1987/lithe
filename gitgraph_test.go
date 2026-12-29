package main

import (
	"reflect"
	"testing"
)

func c(hash string, parents ...string) Commit {
	return Commit{Hash: hash, Parents: parents}
}

func TestLayoutGraphForkAndMerge(t *testing.T) {
	cs := []Commit{
		c("h1", "h2"),
		c("h2", "h3", "h4"),
		c("h3", "h4"),
		c("h4"),
	}
	rows, max := layoutGraph(cs)
	if len(rows) != 4 || max != 2 {
		t.Fatalf("rows=%d max=%d", len(rows), max)
	}
	wantLanes := []int{0, 0, 0, 1}
	for i := range rows {
		if rows[i].Lane != wantLanes[i] {
			t.Fatalf("row %d lane=%d", i, rows[i].Lane)
		}
	}
	if len(rows[1].Out) != 2 || rows[1].Out[0].Hash != "h3" || rows[1].Out[1].Hash != "h4" {
		t.Fatalf("merge out=%#v", rows[1].Out)
	}
	if len(rows[2].Out) != 2 || rows[2].Out[0].Hash != "" || rows[2].Out[1].Hash != "h4" {
		t.Fatalf("converge out=%#v", rows[2].Out)
	}
	if rows[1].Out[0].Color != 0 || rows[1].Out[1].Color != 1 || rows[2].Out[1].Color != 1 {
		t.Fatalf("slot colors: %#v %#v", rows[1].Out, rows[2].Out)
	}

	wantEdges := [][]GraphEdge{
		{{FromCol: 0, ToCol: 0, Kind: EdgeNodeOut}},
		{{FromCol: 0, ToCol: 0, Kind: EdgeNodeOut}, {FromCol: 0, ToCol: 1, Kind: EdgeNodeOut}},
		{{FromCol: 0, ToCol: 1, Kind: EdgeNodeOut}},
		nil,
	}
	for i := range rows {
		if !reflect.DeepEqual(rows[i].Edges, wantEdges[i]) {
			t.Fatalf("row %d edges=%#v want %#v", i, rows[i].Edges, wantEdges[i])
		}
	}
	if rows[0].IsMerge || !rows[1].IsMerge || rows[2].IsMerge || rows[3].IsMerge {
		t.Fatalf("merge flags=%v,%v,%v,%v", rows[0].IsMerge, rows[1].IsMerge, rows[2].IsMerge, rows[3].IsMerge)
	}
	if len(rows[0].In) != 0 {
		t.Fatalf("first row has leading empty lanes in In: %#v", rows[0].In)
	}
	for _, row := range rows {
		if row.Overflow {
			t.Fatalf("unexpected overflow: %+v", row)
		}
	}
}

func TestLayoutGraphLinearRootClearsAllSlots(t *testing.T) {
	rows, max := layoutGraph([]Commit{c("tip", "mid"), c("mid", "root"), c("root")})
	if max != 1 || len(rows) != 3 {
		t.Fatalf("max=%d rows=%d", max, len(rows))
	}
	if len(rows[0].In) != 0 || len(rows[0].Out) != 1 || rows[0].Out[0].Hash != "mid" {
		t.Fatalf("row0 In=%#v Out=%#v", rows[0].In, rows[0].Out)
	}
	if len(rows[1].In) != 1 || rows[1].In[0].Hash != "mid" ||
		len(rows[1].Out) != 1 || rows[1].Out[0].Hash != "root" {
		t.Fatalf("row1 In=%#v Out=%#v", rows[1].In, rows[1].Out)
	}
	if len(rows[2].In) != 1 || rows[2].In[0].Hash != "root" || len(rows[2].Out) != 0 || len(rows[2].Edges) != 0 {
		t.Fatalf("root row In=%#v Out=%#v Edges=%#v", rows[2].In, rows[2].Out, rows[2].Edges)
	}
	for i, row := range rows {
		if row.IsMerge || row.Overflow || row.Lane != 0 {
			t.Fatalf("row %d=%+v", i, row)
		}
	}
}

func TestLayoutGraphOctopusAndDuplicateParents(t *testing.T) {
	parents := []string{"p1", "p2", "p3", "p4"}
	cs := []Commit{c("m", parents...)}
	for _, p := range parents {
		cs = append(cs, c(p))
	}
	rows, max := layoutGraph(cs)
	if max != 4 || len(rows) != 5 {
		t.Fatalf("max=%d rows=%d", max, len(rows))
	}
	if !rows[0].IsMerge || len(rows[0].Edges) != 4 || len(rows[0].Out) != 4 {
		t.Fatalf("octopus=%#v", rows[0])
	}
	for i, p := range parents {
		if rows[0].Out[i].Hash != p || rows[0].Out[i].Color != uint8(i%8) {
			t.Fatalf("octopus out[%d]=%#v", i, rows[0].Out[i])
		}
		want := GraphEdge{FromCol: 0, ToCol: i, Kind: EdgeNodeOut}
		if rows[0].Edges[i] != want {
			t.Fatalf("octopus edge[%d]=%#v want %#v", i, rows[0].Edges[i], want)
		}
	}
	if len(rows[1].Out) != 4 || rows[1].Out[0].Hash != "" || rows[1].Out[1].Hash != "p2" ||
		rows[1].Out[2].Hash != "p3" || rows[1].Out[3].Hash != "p4" {
		t.Fatalf("interior empty slots must stay: %#v", rows[1].Out)
	}
	if len(rows[4].Out) != 0 || rows[4].Lane != 3 {
		t.Fatalf("last parent row=%#v", rows[4])
	}

	dup := []Commit{c("m", "p1", "p2", "p1", "p2"), c("p1"), c("p2")}
	dupRows, dupMax := layoutGraph(dup)
	if dupMax != 2 || !dupRows[0].IsMerge || len(dupRows[0].Edges) != 2 ||
		len(dupRows[0].Out) != 2 || dupRows[0].Out[0].Hash != "p1" || dupRows[0].Out[1].Hash != "p2" {
		t.Fatalf("duplicate parents were not deduplicated: %#v max=%d", dupRows[0], dupMax)
	}
	single := []Commit{c("m", "p1", "p1"), c("p1")}
	singleRows, _ := layoutGraph(single)
	if singleRows[0].IsMerge || len(singleRows[0].Edges) != 1 || len(singleRows[0].Out) != 1 {
		t.Fatalf("duplicate-only parent=%#v", singleRows[0])
	}
}

func TestLayoutGraphOverflowBeyondEightLanes(t *testing.T) {
	parents := []string{"p1", "p2", "p3", "p4", "p5", "p6", "p7", "p8", "p9"}
	cs := []Commit{c("m", parents...)}
	for _, p := range parents {
		cs = append(cs, c(p))
	}
	rows, max := layoutGraph(cs)
	if len(rows) != 10 || max != 9 {
		t.Fatalf("rows=%d max=%d", len(rows), max)
	}
	if rows[0].Lane != 0 || !rows[0].Overflow || len(rows[0].Out) != 9 || rows[0].Out[8].Hash != "p9" {
		t.Fatalf("merge with nine lanes=%#v", rows[0])
	}
	if rows[len(rows)-1].Lane != 8 || !rows[len(rows)-1].Overflow {
		t.Fatalf("ninth lane row must overflow: %#v", rows[len(rows)-1])
	}
	if graphWidth(max) != 120 || graphWidth(8) != 120 || graphWidth(3) != 50 || graphWidth(0) != 8 {
		t.Fatalf("graphWidth: 9=%d 8=%d 3=%d 0=%d", graphWidth(9), graphWidth(8), graphWidth(3), graphWidth(0))
	}
	if GraphRowHeight != 28 || LaneWidth != 14 || GraphDisplayLanes != 8 {
		t.Fatalf("layout constants: %d %d %d", GraphRowHeight, LaneWidth, GraphDisplayLanes)
	}
}

func TestLayoutGraphMissingParentsStopCleanly(t *testing.T) {
	rows, max := layoutGraph([]Commit{c("a", "b"), c("b", "missing")})
	if max != 1 || len(rows) != 2 {
		t.Fatalf("max=%d rows=%d", max, len(rows))
	}
	if len(rows[1].Out) != 1 || rows[1].Out[0].Hash != "missing" || rows[1].Out[0].Color != 0 {
		t.Fatalf("shallow clone parent lane=%#v", rows[1].Out)
	}
	if rows[1].Overflow || rows[1].IsMerge {
		t.Fatalf("shallow row=%+v", rows[1])
	}
}

func TestLayoutGraphConvergesDuplicateLanes(t *testing.T) {
	rows, max := layoutGraphFromLanes([]Commit{c("h")}, []string{"h", "h"})
	if len(rows) != 1 || max != 2 {
		t.Fatalf("rows=%d max=%d", len(rows), max)
	}
	row := rows[0]
	if row.Lane != 0 || len(row.In) != 2 || row.In[0].Hash != "h" || row.In[1].Hash != "h" {
		t.Fatalf("seeded row=%+v", row)
	}
	wantEdge := GraphEdge{FromCol: 1, ToCol: 0, Kind: EdgeNodeIn}
	found := false
	for _, e := range row.Edges {
		if e == wantEdge {
			found = true
		}
	}
	if !found {
		t.Fatalf("converging lane produced no EdgeNodeIn: %#v", row.Edges)
	}
	if len(row.Out) != 0 {
		t.Fatalf("out=%#v", row.Out)
	}
}

func TestLayoutGraphDoesNotMutateInput(t *testing.T) {
	src := []Commit{
		c("a", "b", "c"),
		c("b", "d"),
		c("c"),
		c("d"),
	}
	src[0].Decorations = []Decoration{{Kind: DecHead, Name: "HEAD"}}
	before := make([]Commit, len(src))
	for i := range src {
		before[i] = src[i]
		before[i].Parents = append([]string(nil), src[i].Parents...)
	}
	layoutGraph(src)
	if !reflect.DeepEqual(src, before) {
		t.Fatalf("input mutated:\n got=%#v\nwant=%#v", src, before)
	}
}
