// native/project-all.js — the native view's feature modules for Projects
// (API-projects.md §Projects in the UI). native/main.js imports this file once; each
// module registers its hooks on the native seams (native/ext.js) when
// imported, so a part lands as a new file plus one import line here —
// native/main.js and native/chat.js stay as they are.
//
// One import per line, each in its own slot below (parallel branches merge
// without touching each other's lines).

// U2 the Projects screens: the list menu's item, the list, a project's board, a new task, issues, activity, a new project
import './projects.js';

// U2 a project's settings: status and sign-in, repos, the policy, members, archive and delete
import './project-settings.js';

// U2 a project's conversation: its branch and PRs, the way back, the prep and sign-in cards; Make this a project…
import './project-task.js';

// U2 team projects: the team board, Work on this, the team's changes to review
import './project-team.js';

// D222 a project's wiki, read-only: its pages and one page
import './project-wiki.js';

// D223 the new-project wizard: a screen per step, the repos found and added by a tap, the starter work
import './project-new.js';
