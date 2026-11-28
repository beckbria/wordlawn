package wld

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/bits"
	"slices"

	"wordlawn/pkg/alphabet"
)

const (
	dafsaHeaderSize  = 16
	dafsaNodeSize    = 16
	dafsaFinalBit    = uint32(1) << 31
	dafsaChildrenAll = (uint32(1) << alphabet.NumLetters) - 1
)

func init() {
	extraSectionBuilders = append(extraSectionBuilders, buildDAFSASections)
	extraSectionParsers = append(extraSectionParsers, parseDAFSASections)
}

// DAFSA is an immutable, zero-copy view of a minimized Deterministic Acyclic Finite State Automaton.
type DAFSA struct {
	data      []byte
	numNodes  uint32
	numEdges  uint32
	root      uint32
	edgesOff  int
}

func parseDAFSASections(d *Dictionary, sections map[SectionID][]byte) error {
	for _, sid := range []SectionID{SectionForwardDAFSA, SectionReverseDAFSA} {
		sec, ok := sections[sid]
		if !ok || len(sec) == 0 {
			continue
		}
		a, err := parseDAFSA(sec)
		if err != nil {
			return fmt.Errorf("section %d: %w", sid, err)
		}
		d.extra[sid] = a
	}
	return nil
}

func parseDAFSA(sec []byte) (*DAFSA, error) {
	if len(sec) < dafsaHeaderSize {
		return nil, fmt.Errorf("%w: dafsa header too short", ErrInvalidFormat)
	}
	numNodes := binary.LittleEndian.Uint32(sec[0:4])
	numEdges := binary.LittleEndian.Uint32(sec[4:8])
	root := binary.LittleEndian.Uint32(sec[8:12])
	edgesOff := dafsaHeaderSize + int(numNodes)*dafsaNodeSize
	need := edgesOff + int(numEdges)*4
	if numNodes == 0 || root >= numNodes || edgesOff < dafsaHeaderSize || need != len(sec) {
		return nil, fmt.Errorf("%w: dafsa bounds mismatch", ErrInvalidFormat)
	}
	// Validate edge offsets and target IDs once on load so traversal never panics.
	for i := uint32(0); i < numNodes; i++ {
		p := dafsaHeaderSize + int(i)*dafsaNodeSize
		mask := binary.LittleEndian.Uint32(sec[p:p+4]) & dafsaChildrenAll
		eOff := binary.LittleEndian.Uint32(sec[p+4 : p+8])
		deg := uint32(bits.OnesCount32(mask))
		if uint64(eOff)+uint64(deg) > uint64(numEdges) {
			return nil, fmt.Errorf("%w: dafsa node %d edge slice out of bounds", ErrInvalidFormat, i)
		}
	}
	for i := uint32(0); i < numEdges; i++ {
		p := edgesOff + int(i)*4
		target := binary.LittleEndian.Uint32(sec[p : p+4])
		if target >= numNodes {
			return nil, fmt.Errorf("%w: dafsa edge %d target %d out of bounds", ErrInvalidFormat, i, target)
		}
	}
	return &DAFSA{
		data:     sec,
		numNodes: numNodes,
		numEdges: numEdges,
		root:     root,
		edgesOff: edgesOff,
	}, nil
}

// ForwardDAFSA returns the forward minimized automaton (nil if absent).
func (d *Dictionary) ForwardDAFSA() *DAFSA {
	if v, ok := d.extra[SectionForwardDAFSA].(*DAFSA); ok {
		return v
	}
	return nil
}

// ReverseDAFSA returns the reversed-word minimized automaton (nil if absent).
func (d *Dictionary) ReverseDAFSA() *DAFSA {
	if v, ok := d.extra[SectionReverseDAFSA].(*DAFSA); ok {
		return v
	}
	return nil
}

// Root returns the root state ID.
func (a *DAFSA) Root() uint32 { return a.root }

// NodeCount returns the total number of minimized states.
func (a *DAFSA) NodeCount() uint32 { return a.numNodes }

// EdgeCount returns the total number of transitions.
func (a *DAFSA) EdgeCount() uint32 { return a.numEdges }

func (a *DAFSA) rawMask(state uint32) uint32 {
	p := dafsaHeaderSize + int(state)*dafsaNodeSize
	return binary.LittleEndian.Uint32(a.data[p : p+4])
}

// IsFinal reports whether state terminates a valid canonical dictionary word.
func (a *DAFSA) IsFinal(state uint32) bool {
	return a.rawMask(state)&dafsaFinalBit != 0
}

// ChildMask returns the 26-bit mask of outgoing letter transitions from state.
func (a *DAFSA) ChildMask(state uint32) uint32 {
	return a.rawMask(state) & dafsaChildrenAll
}

// PathCount returns the exact number of unique canonical words reachable from state.
func (a *DAFSA) PathCount(state uint32) uint32 {
	p := dafsaHeaderSize + int(state)*dafsaNodeSize
	return binary.LittleEndian.Uint32(a.data[p+8 : p+12])
}

// MaxLogFreq returns an admissible upper bound on LogFreq for all words reachable from state.
func (a *DAFSA) MaxLogFreq(state uint32) uint16 {
	p := dafsaHeaderSize + int(state)*dafsaNodeSize
	return binary.LittleEndian.Uint16(a.data[p+12 : p+14])
}

// Step follows transition letter (0..25) from state in O(1) using popcount indexing.
func (a *DAFSA) Step(state uint32, letter byte) (uint32, bool) {
	if letter >= alphabet.NumLetters {
		return 0, false
	}
	p := dafsaHeaderSize + int(state)*dafsaNodeSize
	mask := binary.LittleEndian.Uint32(a.data[p:p+4]) & dafsaChildrenAll
	bit := uint32(1) << letter
	if mask&bit == 0 {
		return 0, false
	}
	eOff := binary.LittleEndian.Uint32(a.data[p+4 : p+8])
	rank := uint32(bits.OnesCount32(mask & (bit - 1)))
	ep := a.edgesOff + int(eOff+rank)*4
	return binary.LittleEndian.Uint32(a.data[ep : ep+4]), true
}

// WalkPrefix descends canon from the root, returning the reached state or (0, false).
func (a *DAFSA) WalkPrefix(canon []byte) (uint32, bool) {
	st := a.root
	for _, c := range canon {
		next, ok := a.Step(st, c)
		if !ok {
			return 0, false
		}
		st = next
	}
	return st, true
}

// Contains reports whether canon is accepted by the DAFSA.
func (a *DAFSA) Contains(canon []byte) bool {
	st, ok := a.WalkPrefix(canon)
	return ok && a.IsFinal(st)
}

// ForEachChild invokes fn for each outgoing transition from state in ascending letter order.
func (a *DAFSA) ForEachChild(state uint32, fn func(letter byte, next uint32) bool) {
	p := dafsaHeaderSize + int(state)*dafsaNodeSize
	mask := binary.LittleEndian.Uint32(a.data[p:p+4]) & dafsaChildrenAll
	eOff := binary.LittleEndian.Uint32(a.data[p+4 : p+8])
	idx := uint32(0)
	for mask != 0 {
		c := byte(bits.TrailingZeros32(mask))
		ep := a.edgesOff + int(eOff+idx)*4
		next := binary.LittleEndian.Uint32(a.data[ep : ep+4])
		if !fn(c, next) {
			return
		}
		mask &= mask - 1
		idx++
	}
}

// WalkSubtrie enumerates all canonical words beginning with prefix (lexicographically) by DFS.
// The slice passed to fn is reused across calls.
func (a *DAFSA) WalkSubtrie(prefix []byte, fn func(canon []byte) bool) {
	start, ok := a.WalkPrefix(prefix)
	if !ok {
		return
	}
	buf := make([]byte, len(prefix), MaxWordLength)
	copy(buf, prefix)
	var dfs func(state uint32) bool
	dfs = func(state uint32) bool {
		if a.IsFinal(state) {
			if !fn(buf) {
				return false
			}
		}
		cont := true
		a.ForEachChild(state, func(c byte, next uint32) bool {
			buf = append(buf, c)
			cont = dfs(next)
			buf = buf[:len(buf)-1]
			return cont
		})
		return cont
	}
	dfs(start)
}

// --- Incremental Minimal DAFSA Builder (Daciuk et al.) ---

type dafsaInputWord struct {
	canon   []byte
	maxFreq uint16
}

type buildNode struct {
	id         uint32
	isFinal    bool
	maxLogFreq uint16
	childMask  uint32
	children   [alphabet.NumLetters]uint32
}

type uncheckedEdge struct {
	parent *buildNode
	letter byte
	child  *buildNode
}

func buildDAFSASections(entries []preparedEntry, _ *[MaxWordLength + 2]uint32) ([]sectionSpec, error) {
	fwdWords := collectUniqueCanon(entries, false)
	revWords := collectUniqueCanon(entries, true)

	fwdBytes := compileDAFSA(fwdWords)
	revBytes := compileDAFSA(revWords)

	return []sectionSpec{
		{id: SectionForwardDAFSA, data: fwdBytes},
		{id: SectionReverseDAFSA, data: revBytes},
	}, nil
}

func collectUniqueCanon(entries []preparedEntry, reverse bool) []dafsaInputWord {
	if len(entries) == 0 {
		return nil
	}
	raw := make([]dafsaInputWord, len(entries))
	for i, e := range entries {
		var c []byte
		if reverse {
			c = make([]byte, len(e.canon))
			for j := range e.canon {
				c[j] = e.canon[len(e.canon)-1-j]
			}
		} else {
			c = e.canon
		}
		raw[i] = dafsaInputWord{canon: c, maxFreq: e.logFreq}
	}
	slices.SortFunc(raw, func(a, b dafsaInputWord) int {
		return bytes.Compare(a.canon, b.canon)
	})
	out := raw[:0]
	for _, w := range raw {
		if len(out) > 0 && bytes.Equal(out[len(out)-1].canon, w.canon) {
			if w.maxFreq > out[len(out)-1].maxFreq {
				out[len(out)-1].maxFreq = w.maxFreq
			}
			continue
		}
		out = append(out, w)
	}
	return out
}

func nodeSignature(n *buildNode) string {
	deg := bits.OnesCount32(n.childMask)
	buf := make([]byte, 5+deg*4)
	if n.isFinal {
		buf[0] = 1
	}
	binary.LittleEndian.PutUint32(buf[1:5], n.childMask)
	pos := 5
	m := n.childMask
	for m != 0 {
		c := bits.TrailingZeros32(m)
		binary.LittleEndian.PutUint32(buf[pos:pos+4], n.children[c])
		pos += 4
		m &= m - 1
	}
	return string(buf)
}

func compileDAFSA(words []dafsaInputWord) []byte {
	root := &buildNode{}
	var finalized []*buildNode
	register := make(map[string]uint32, len(words))
	var unchecked []uncheckedEdge

	minimize := func(downTo int) {
		for len(unchecked) > downTo {
			top := unchecked[len(unchecked)-1]
			unchecked = unchecked[:len(unchecked)-1]
			ch := top.child
			sig := nodeSignature(ch)
			if existingID, ok := register[sig]; ok {
				ex := finalized[existingID]
				if ch.maxLogFreq > ex.maxLogFreq {
					ex.maxLogFreq = ch.maxLogFreq
				}
				top.parent.children[top.letter] = existingID
			} else {
				ch.id = uint32(len(finalized))
				finalized = append(finalized, ch)
				register[sig] = ch.id
				top.parent.children[top.letter] = ch.id
			}
			if ch.maxLogFreq > top.parent.maxLogFreq {
				top.parent.maxLogFreq = ch.maxLogFreq
			}
		}
	}

	var prev []byte
	for _, w := range words {
		common := 0
		for common < len(prev) && common < len(w.canon) && prev[common] == w.canon[common] {
			common++
		}
		minimize(common)

		var node *buildNode
		if len(unchecked) == 0 {
			node = root
		} else {
			node = unchecked[len(unchecked)-1].child
		}
		if w.maxFreq > node.maxLogFreq {
			node.maxLogFreq = w.maxFreq
		}
		for i := common; i < len(w.canon); i++ {
			c := w.canon[i]
			next := &buildNode{maxLogFreq: w.maxFreq}
			node.childMask |= uint32(1) << c
			unchecked = append(unchecked, uncheckedEdge{parent: node, letter: c, child: next})
			node = next
		}
		node.isFinal = true
		if w.maxFreq > node.maxLogFreq {
			node.maxLogFreq = w.maxFreq
		}
		prev = w.canon
	}
	minimize(0)

	root.id = uint32(len(finalized))
	finalized = append(finalized, root)

	// Because children are always finalized before parents, ascending node ID order is reverse topological order.
	// Use each node's accumulated n.maxLogFreq directly rather than pulling up from merged suffix children
	// so prefix states retain exact subtree frequency maxima.
	numNodes := uint32(len(finalized))
	pathCounts := make([]uint32, numNodes)
	var totalEdges uint32
	for i, n := range finalized {
		var cnt uint32
		if n.isFinal {
			cnt = 1
		}
		m := n.childMask
		for m != 0 {
			c := bits.TrailingZeros32(m)
			cid := n.children[c]
			cnt += pathCounts[cid]
			totalEdges++
			m &= m - 1
		}
		pathCounts[i] = cnt
	}

	edgesOff := dafsaHeaderSize + int(numNodes)*dafsaNodeSize
	out := make([]byte, edgesOff+int(totalEdges)*4)
	binary.LittleEndian.PutUint32(out[0:4], numNodes)
	binary.LittleEndian.PutUint32(out[4:8], totalEdges)
	binary.LittleEndian.PutUint32(out[8:12], root.id)

	var edgeCursor uint32
	for i, n := range finalized {
		p := dafsaHeaderSize + i*dafsaNodeSize
		mask := n.childMask & dafsaChildrenAll
		if n.isFinal {
			mask |= dafsaFinalBit
		}
		binary.LittleEndian.PutUint32(out[p:p+4], mask)
		binary.LittleEndian.PutUint32(out[p+4:p+8], edgeCursor)
		binary.LittleEndian.PutUint32(out[p+8:p+12], pathCounts[i])
		binary.LittleEndian.PutUint16(out[p+12:p+14], n.maxLogFreq)

		m := n.childMask & dafsaChildrenAll
		for m != 0 {
			c := bits.TrailingZeros32(m)
			ep := edgesOff + int(edgeCursor)*4
			binary.LittleEndian.PutUint32(out[ep:ep+4], n.children[c])
			edgeCursor++
			m &= m - 1
		}
	}
	return out
}
