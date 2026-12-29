// Package qa holds the independent QA suite for the M1 final UAT
// (docs/v2/evidence/m1-final-uat-hardening-report.md).
//
// Files without a build tag are regression tests that pass on the audited
// HEAD and guard behaviour the report relies on.
//
// Files tagged qarepro reproduce open QA findings: each test asserts the
// expected behaviour and fails on the audited HEAD. A fix removes the tag
// from the matching test so it joins the regular suite. Run them with
//
//	go test -tags qarepro -count=1 -v ./tests/qa/
package qa
