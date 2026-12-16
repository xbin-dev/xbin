package nativepack

import (
	"reflect"
	"testing"
)

// covers D349 — the scanner finds every static import, export-from and
// literal import(), and nothing inside comments, strings, template text or
// regular expressions; a computed import() is reported without a specifier.
func TestScan(t *testing.T) {
	src := `#!/usr/bin/env node
import a from './a.js';
import * as b from "./b.js";
import { c, d as e } from './c.js';
import def, { f } from './d.js';
import './side.js';
import { "str name" as g } from './strname.js';
export * from './re1.js';
export * as ns from './re2.js';
export { h } from './re3.js';
export { local };
export const x = 1;
// import nope from './comment.js';
/* import nope2 from './block.js'; */
const s = "import nope3 from './string.js'";
const t = ` + "`import nope4 from './tpl.js' ${await import('./intpl.js')}`" + `;
const re = /import ('\.\/regex\.js')/g;
const q = a / 2 / 3; import('./afterdiv.js');
const m = import.meta.url;
const lazy = () => import('./lazy.js');
const comp = import(name);
const comp2 = import('./x/' + name);
const tpl = import(` + "`./tplplain.js`" + `);
const tpl2 = import(` + "`./tpl/${name}.js`" + `);
obj.import('./method.js');
import from from './from.js';
import {
  multi,
  line,
} from './multi.js';
const r2 = x.split(/\//); import('./afterre.js');
if (a) { } /import('.\/re3.js')/.test(s);
const v = await import(mode === 'ws' ? './ws.js' : './main.js');
const v2 = import(a ? './x.js' : b ? './y.js' : './z.js', { with: { type: 'json' } });
const v3 = import(a ? './x.js' : other);
const v4 = import(cfg?.x ?? './d.js');
`
	got := Scan([]byte(src))
	want := []Import{
		{"./a.js", false, 2}, {"./b.js", false, 3}, {"./c.js", false, 4}, {"./d.js", false, 5},
		{"./side.js", false, 6}, {"./strname.js", false, 7},
		{"./re1.js", false, 8}, {"./re2.js", false, 9}, {"./re3.js", false, 10},
		{"./intpl.js", true, 16},
		{"./afterdiv.js", true, 18},
		{"./lazy.js", true, 20},
		{"", true, 21}, {"", true, 22},
		{"./tplplain.js", true, 23}, {"", true, 24},
		{"./from.js", false, 26},
		{"./multi.js", false, 30},
		{"./afterre.js", true, 31},
		{"./ws.js", true, 33}, {"./main.js", true, 33},
		{"./x.js", true, 34}, {"./y.js", true, 34}, {"./z.js", true, 34},
		{"", true, 35},
		{"", true, 36},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Scan:\n got %v\nwant %v", got, want)
	}
}

func TestScanUnterminated(t *testing.T) {
	// broken sources end the scan quietly, never panic or loop
	for _, src := range []string{"import", "import {", "import { a", "import(", "export *", "`${", "/* x", "'abc", "import x from", "a = /[/"} {
		_ = Scan([]byte(src))
	}
}
