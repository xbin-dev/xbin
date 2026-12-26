// native/project-all.js — the native view's feature modules for Projects
// (API-projects.md §Projects in the UI). native/main.js imports this file once; each
// module registers its hooks on the native seams (native/ext.js) when
// imported, so a part lands as a new file plus one import line here —
// native/main.js and native/chat.js stay as they are.
//
// One import per line, each in its own slot below (parallel branches merge
// without touching each other's lines).

// the Projects list; one project: its tasks, feed, wiki and people; a new task, tasks from issues
import './projects.js';
import './project-board.js';
import './project-forms.js';

// a task: its own screen, what it does in its conversation; what it changed
import './project-task.js';
import './project-change.js';
import './project-upgrade.js';

// what moves it (its coordinator, agents, tokens, repos, sandbox); its settings
import './project-status.js';
import './project-settings.js';

// a wiki's page; team projects: the team board, Work on this, the team's changes to review
import './project-wiki.js';
import './project-team.js';

// a new project
import './project-new.js';
