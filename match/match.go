// Generate a line matcher from a bunch of line matching specs.
//
// Usage:
//	genmatch spec-file matcher-file
//
// The spec file has lines with <pattern><sep><category> where <sep> is one or more tab characters,
// <category> is any string, and <pattern> is a glob.  The ordering of globs does not matter.
//
// When run, the matcher accepts a string of input and returns a nonempty <category> string if the
// line matches and an empty line otherwise.  The returned string characterizes its match.  There
// are a great many input strings and the speed of the matcher is important.
//
// Recall the semantics of a glob: '*' matches zero or more characters except '/' and '?' matches
// any one character except '/'.  Notably, '.' is taken literally; these are not regexes.
//
// The specs and input are highly specialized and the matcher is allowed to make use of some of the
// following facts to optimize the matching:
//
// - In almost all cases, "*" appears only at the beginning and end of patterns (if that) and "?"
//   does not appear at all.
// - In only a few cases, there are "?" and "*" internal to a pattern.
// - In many cases, the pattern starts with not just "*" but "*/" and frequently ends with not just
//   "*" but "/*".
// - In the normal case, *almost every* input string will be matched by a pattern that has no
//   wildcards except at the beginning and end (ie by a literal substring).
// - There is a large number of distinct <categories>.
// - Many inputs are repeated, and typically if a pattern matches two strings s1 and s2 then s1==s2
package main

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// TODO: testing
// - probably a file with a very large number of strings taken from the exe fields of process records
// - but this is not running on fox or anywhere currently
// - must wait for sonar data from saga

func main() {
	args := FlagParse("matchgen", "spec-file", "matcher-file")
	simple, complex := readInput(args[0])

	// The generated matcher will use an automaton to match all simple cases and return the category
	// string, and if that fails to find a match it will fall back to matching all the complex
	// cases, one after the other.  This is probably good enough.  In the common case, every input
	// character will be examined at most once.
	//
	// The easy way to do this is to build an NFA with separate non-mergeable accepting states for
	// all the patterns, then convert that to a DFA, then generate goto-heavy code from that.  DFA
	// minimization is probably not important?
	//
	// The input will have a separate synthesized token for start-of-input and another one for
	// end-of-input, which will be matched by the automaton for suffix and prefix matches.

	dfa := generateDfa(simple)
	fallback := generateFallback(complex)
	...
}


func blan() {
	// We generate a matcher that first tests with a simple automaton, and this handles ascii
	// prefix, infix, suffix, and exact matches.  If need be, it falls back to a globber.  The trick
	// is to know, when we enter a failure state, whether globbing is needed.  That will take a
	// little more work but probably amounts to looking for substrings of the glob and recording
	// somehow in the state machine whether those are encountered during matching.
	//
	//
	// Note most are infix so there's not much to be gained from handling prefix/suffix specially.
	//
	// I think there's really no reason not to just build the dfa and then run it, even though there
	// are other strategies that would work.
	//
	// to generate the dfa, it's easiest to generate the nfa and convert, groan.
	//
	// we could generate infix matches and then add logic for prefix/suffix.  this is dead simple:
	// we can construct the dfa directly?  and HOW DO WE TRACK THE STATE SO THAT WE CAN EMIT THE
	// RIGHT KEY?
	//
	// Note there is no backtracking, but there are sets of possibilities...
	//
	//  ac, abc, ace =>
	//
	//  a => { c => { $ => {}, e => {} }, b => { c => {} } }

	var tree node
	for _, s := range simple {
		insert(&tree, s.s, s)
	}

	generate(&tree)
}

// We can't use the regex engine directly b/c we expect to almost always match and then we'd just end
// up looking up the string again to get the final state.  We'd want to get a match number out
// for a quick table lookup.  So the right thing to do is to have multiple final states - one for each
// key - but then do nfa->dfa conversion for the rest of it, and then generate code for the dfa.
//
// The conversion must keep separate accepting states separate, they can't be merged because they
// have different keys.
//
// Really some kind of suffix matching problem, once we've consumed abcd but gotten to a reject
// state we're looking for somewhere else that has also consumed bcd / cd / d, in order of
// desirability.

type node struct {
	// If there are no matches in children for the next char of the input, or there is no next char,
	// then this is a final accepting state if accept is not nil, otherwise it is a rejecting
	// (interior) state.  If, during construction, there is more than one accept value then the
	// input set is overcomplicated
	accept   *simpl
	children map[byte]*node
}

func insert(root *node, s string, info *simpl) {
	if s == "" {
		if root.accept != nil {
			fmt.Printf("Collision:\n")
			fmt.Printf("  %s %v %v %s\n", root.accept.s, root.accept.prefix, root.accept.suffix, root.accept.key)
			fmt.Printf("  %s %v %v %s\n", info.s, info.prefix, info.suffix, info.key)
		} else {
			root.accept = info
		}
	} else {
		if root.children == nil {
			root.children = make(map[byte]*node)
		}
		next := root.children[s[0]]
		if next == nil {
			next = new(node)
			root.children[s[0]] = next
		}
		insert(next, s[1:], info)
	}
}

var nextLabel = 1

func generate(n *node) {
	label := nextLabel
	nextLabel++
	fmt.Printf(`
func match(s []byte) string {
	i := 0
	goto S%d
`, label)
	descend(n, label)
	fmt.Printf(`Reject:	return ""
}
`)
}

func descend(n *node, label int) {
	fmt.Printf(`S%d:	if i == len(input) { goto A%d }
`, label, label)
	firstLabel := nextLabel
	if len(n.children) > 0 {
		fmt.Printf(`	switch input[i] {
`)
		for c, _ := range n.children {
			nextState := nextLabel
			nextLabel++
			fmt.Printf(`	case '%c': i++; goto S%d
`, c, nextState)
		}
		fmt.Printf(`	}
`)
	}
	fmt.Printf(`A%d:`, label)
	if n.accept == nil {
		fmt.Printf(`	goto Reject
`)
	} else {
		if n.accept.suffix {
			fmt.Printf(`	if i < len(input) { goto Reject }
`)
		}
		if n.accept.prefix {
			fmt.Printf(`	if i > %d { goto Reject }
`, len(n.accept.s))
		}
		fmt.Printf(`	return %v
`, n.accept.key)
	}
	for _, next := range n.children {
		nextState := firstLabel
		firstLabel++
		descend(next, nextState)
	}
}

func isAscii(s string) bool {
	for _, c := range s {
		if c < 32 || c > 127 {
			return false
		}
	}
	return true
}

func runMatcher() {
	matched := 0
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		l := scanner.Text()
		if match(l) { // in a different file
			matched++
		}
	}
	fmt.Printf("Matched: %d\n", matched)
}

//

// synthetic marker $ necessary to trigger backtracking but ^ is not desirable except allows early
// out.  R = Reject.  A(n) = accept with key n.  P(n) = accept with n iff at start of input (ie
// current pos == length of pattern).
//
// 0: abcd  <- the d is accepting
// 1: acd$  <- the $ is accepting
// 2: bc    <- the c is accepting
//
// So the following is wrong in part, eg, the state bc may not exist?  Tricky b/c if we get to abc
// and see e then this is really an A(2) b/c the end is bc, so this is important.  This is b/c the
// intermediate bc and final bc were merged?  this is tricky.  automata theory is about recognizing
// the full string and may not apply?  it's more a parser problem where subsequent subsequences
// match the input and result in a string of parses?  as in, "bc" is one nonterminal and we can have
// prog ::= "bc" | "a" "bc" "d".  Or maybe the state chart is that there's "bc" -eps-> accept but
// in the other context where "bc" appears there is not.  That seems more likely.
//
// 0 -a-> 1 -b-> 2 -c-> 3 -d-> 4 -eps-> A(0)
// 5 -a-> 6 -c-> 7 -d-> 8 -$-> 9 -eps-> A(1)
// 10 -b-> 11 -c-> 12 -eps-> A(2)
// S -eps-> 0
// S -eps-> 5
// S -eps-> 10

// "" -$-> R
// "" -a-> "a"
// "" -b-> "b"
// "" -c-> ""
// "" -d-> ""
// "a" -$-> R
// "a" -a-> "a"
// "a" -b-> "ab"
// "a" -c-> "ac"
// "a" -d-> ""
// "b" -$-> R
// "b" -a-> "a"
// "b" -b-> "b"
// "b" -c-> A(2)   <-- this is right
// "b" -d-> ""
// "ab" -$-> R
// "ab" -a-> "a"
// "ab" -b-> "b"
// "ab" -c-> "abc"
// "ab" -d-> ""
// "ac" -$-> R
// "ac" -a-> "a"
// "ac" -b-> "b"
// "ac" -c-> ""
// "ac" -d-> "acd"
// "bc" -$-> A(2)
// "bc" -a-> "a"
// "bc" -b-> "b"
// "bc" -c-> ""
// "bc" -d-> ""
// "abc" -$-> "bc"  ????

type lineno struct {
	line int
}

type simpl struct {
	line           lineno
	prefix, suffix bool
	s              string
	key            string
}

type compl struct {
	line lineno
	s    string
	key  string
}

// Read input and sort into simple and complex cases, where simple cases are ascii and have at most
// a * at the beginning and end; every other case is complex.
func readInput(filename string) ([]*simpl, []*compl) {
	inf, err := os.Open(filename)
	if err != nil {
		log.Fatal(err)
	}
	defer inf.Close()

	scanner := bufio.NewScanner(inf)
	var simple []*simpl
	var complex []*compl
	simpleRe := regexp.MustCompile(`^(\*?)([^*?]+)(\*?)$`)
	var line int
	for scanner.Scan() {
		line++
		a, b, _ := strings.Cut(scanner.Text(), "\t")
		b = strings.TrimSpace(b)
		if m := simpleRe.FindStringSubmatch(a); m != nil {
			if isAscii(m[2]) {
				simple = append(simple, &simpl{line: lineno{line}, prefix: m[1] != "", suffix: m[3] != "", s: m[2], key: b})
			} else {
				complex = append(complex, &compl{line: lineno{line}, a, b})
			}
		} else {
			complex = append(complex, &compl{line: lineno{line}, a, b})
		}
	}

	// for _, c := range complex {
	// 	fmt.Println(c.s)
	// }

	// for _, c := range simple {
	// 	fmt.Println(c.s, c.prefix, c.suffix, c.key)
	// }

	return simple, complex
}
