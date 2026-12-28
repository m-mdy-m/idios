;;;; nodecode.asd --- the Nodecode core as vendored into IDIOS (see UPSTREAM.md).
;;;;
;;;; SPDX-License-Identifier: MIT

;;; --- the version this system declares -----------------------------------------
;;; The version carries the commit, not just the base: a checkout has git to
;;; ask — the short HEAD of the tree this file is loaded from — and a packed
;;; build is stamped with the revision it was cut from. tools/release/pack.sh
;;; builds a `git archive' of a revision in a throwaway tree with no .git and
;;; sets NODECODE_BUILD_COMMIT, which outranks git precisely because git cannot
;;; answer there. One rule, so the form every reader reaches for —
;;; `(asdf:component-version (asdf:find-system "nodecode"))' — and the image's
;;; *USER-AGENT-VERSION* (engine/provider.lisp) never disagree.

(defun nodecode-version (declared)
  "DECLARED — the base the defsystem form below declares — with the commit
this build names riding it: the build's own stamp first, then the short
commit of the tree git is asked in. A tree that can name neither reports the
bare base, which is the one honest thing left to say. Any +suffix DECLARED
already carries is dropped first, so reloading this file recomputes instead
of stacking."
  (flet ((word (text &aux (trimmed (string-trim '(#\Space #\Tab #\Newline #\Return) (or text ""))))
           (and (plusp (length trimmed)) trimmed)))
    (let ((base (subseq declared 0 (position #\+ declared)))
          (commit (or (word (uiop:getenv "NODECODE_BUILD_COMMIT"))
                      (ignore-errors
                       (word (uiop:run-program '("git" "rev-parse" "--short" "HEAD")
                                               :directory (or (ignore-errors
                                                               (asdf:system-source-directory "nodecode"))
                                                              (uiop:getcwd))
                                               :output :string
                                               :error-output nil
                                               :ignore-error-status t))))))
      (format nil "~a~@[+~a~]" base commit))))

;; Which OpenSSL cl+ssl opens on a Mac: the OpenSSL 3 a release build is
;; pointed at (NODECODE_BUILD_MAC_OPENSSL), which the release carries in its
;; lib/ folder, else Homebrew's openssl@3 by its own versioned path, never
;; the unversioned `openssl' Homebrew now points at OpenSSL 4
;; (src/lib/openssl.lisp). A system of its own because it must load before
;; cl+ssl does, and nodecode's own files load after every dependency.
(defsystem "nodecode/openssl"
  :description "On a Mac, cl+ssl opens the OpenSSL 3 the release carries by its versioned name."
  :license "MIT"
  :depends-on ("cl+ssl/config")
  :components ((:file "src/lib/openssl")))

(defsystem "nodecode"
  :description "A self-modifying agent organism in SBCL: gateway, session, turn loop, and heredity."
  :license "MIT"
  :version "0.1.23"
  ;; Dependency amendment seam.
  ;; A1 added: shasht (JSON codec) and two SBCL contribs.
  ;;
  ;; The contribs are deliberate: both load zero entries into
  ;; sb-sys:*shared-objects*, which keeps SAVE-LISP-AND-DIE (A6) and fork (A4)
  ;; free of foreign library state. sb-bsd-sockets is what the gateway suite
  ;; binds an ephemeral port through to learn a free one; sb-posix carries the
  ;; fcntl lease, chmod, and process seams.
  ;; A2 added: dexador (provider HTTP) and uiop (env lookup; already present as
  ;; an ASDF dependency, named for clarity).
  ;; A3 added: sqlite (cl-sqlite, durable transcript). It loads libsqlite3, and a
  ;; connection holds a C pointer in the heap, so store.lisp closes the handle on
  ;; SB-EXT:*SAVE-HOOKS* and disowns it after fork. See that file's header.
  ;; cl+ssl is named because the event log's SHA-256 is libcrypto's
  ;; EVP_Digest (store/events.lisp), which cl+ssl loads for TLS at every
  ;; start (it was already in the image through dexador). No ironclad system
  ;; is named: the cells that use one name it, and nodecode/bin carries
  ;; the whole of it.
  ;; G0 added: clack + clack-handler-hunchentoot (HTTP/WS server) and
  ;; websocket-driver (RFC-6455 framing). clack-handler-hunchentoot must be
  ;; named explicitly so clackup resolves :hunchentoot; websocket-driver
  ;; provides the wsd: nickname used by gateway.lisp and the shell's client
  ;; (client/client.lisp, client/client-boot.lisp).
  ;; textrules added: cl-ppcre. The waist's pattern-rule engine needs real
  ;; word boundaries and match POSITIONS — allow-overrides are span-scoped
  ;; rather than whole-text (see lib/textrules.lisp) — so SEARCH cannot
  ;; serve it.
  ;; term: bordeaux-threads is named because the terminal core's worker and
  ;; input thread call bt2 directly (it was already in the image through
  ;; clack, so nothing new is fetched). It loads no shared object; neither
  ;; does the core's one sb-alien ioctl. sb-concurrency is SBCL's own
  ;; mailbox, the queue under the terminal core's loop and the channel
  ;; kit's workers: a pure-Lisp contrib, no shared object.
  ;; The tuition dependency left with the cutover to src/term/, and with it
  ;; serapeum, trivial-channels and version-string, which nothing else in the
  ;; image pulls.
  ;; flexi-streams is named because READ-EVENTS decodes a binary event
  ;; stream through it (it was already in the image through hunchentoot, so
  ;; nothing new is fetched); alexandria because the waist and the cells
  ;; read and write whole files through it (it came in through dexador).
  ;; nodecode/openssl comes first: it names the OpenSSL that cl+ssl, which
  ;; dexador loads, will open.
  :depends-on ("nodecode/openssl"
               "bordeaux-threads"
               "shasht"
               "cl-ppcre"
               "dexador"
               "flexi-streams"
               "alexandria"
               "sqlite"
               "cl+ssl"
               "cl-base64"
               "uiop"
               "clack"
               "clack-handler-hunchentoot"
               "websocket-driver"
               ;; The image codecs FIT-IMAGE shrinks pictures through
               ;; (engine/image-fit): chipz inflates PNG (it was already in
               ;; the image through dexador), salza2 deflates it, and
               ;; cl-jpeg reads and writes baseline JPEG. All three Lisp.
               "chipz"
               "salza2"
               "cl-jpeg"
               (:require "sb-bsd-sockets")
               (:require "sb-posix")
               (:require "sb-concurrency"))
  :serial t
  :components
  ((:module "src"
    :serial t
    :components
    ((:file "package")
     ;; conditions precedes everything with a refusal to declare, which is
     ;; every file below: DEFINE-ERROR is the one place a condition's slot,
     ;; initarg, reader, and report argument agree by construction.
     (:file "lib/conditions")
     ;; paths: startup-resolved home and source roots. Every
     ;; file below that names a file under $HOME declares it through
     ;; DEFINE-STARTUP-PARAMETER.
     (:file "lib/paths")
     ;; os: the shell, processes, locks, files — one arm per platform,
     ;; behind names that say what is needed, never where.
     (:file "lib/os")
     ;; dial: how a peer is reached by name -- every address, IPv6 first,
     ;; raced -- installed on usocket's connect before any file below dials.
     (:file "lib/dial")
     ;; json precedes everything: the decoded-wire-value waist (JSON-VALUE,
     ;; WITH-JSON) is what every file below reads foreign payloads through,
     ;; starting with frame's envelope fields.
     (:file "lib/json")
     ;; contract: the strict dialect of the same wire types, declared.
     ;; DEFINE-CONTRACT states one boundary payload once and derives the
     ;; record it materializes, the decoder, the encoder and the JSON-Schema
     ;; projection a catalog advertises. After json, whose +JSON-TYPES+ is
     ;; its type vocabulary; before every boundary that declares one.
     (:file "lib/contract")
     ;; config: typed section accessors over the decoded shared config —
     ;; the one owner of the accessor family the channel kit and guard
     ;; cells previously each carried a copy of.
     (:file "lib/config")
     ;; textrules: compiled deny/allow pattern rules over one text, the
     ;; relocated guard policy engine with the vocabulary stripped.
     (:file "lib/textrules")
     (:file "lib/verbs")
     ;; worlds: where the other coding agents keep their homes, and the
     ;; stat-only probe over that table. Data the first frame reads before
     ;; any folder loads; the import folder's readers stand on it.
     (:file "import/worlds")
     ;; text: the plain helpers every folder reaches for -- one line, a cut,
     ;; the lines, the distinct ones, a file's text, a project's root.
     (:file "lib/text")
     (:file "idios-vars" :pathname "../idios/vars")
     (:file "gateway/invocation")
     (:file "gateway/protocol")
     (:file "store/store")
     ;; standby precedes events: the append gate consults the registry of ids
     ;; minted but not yet durable, and the registry names nothing in events.
     (:file "store/standby")
     (:file "store/events")
     ;; state follows events: the KV appends its DDL after the envelope
     ;; schema and stamps log_seq from the events table.
     (:file "store/state")
     ;; bodies: the exact request bodies as deltas, its table appended to
     ;; the schema after the KV's.
     (:file "store/bodies")
     (:file "session/identity")
     ;; sessions follows identity: a session whole -- deleted, exported,
     ;; imported -- is every table's rows by its id, and asks whether an id
     ;; is a session the way identity answers it.
     (:file "store/sessions")
     (:file "organism/gc")
     ;; hook: the around-chain primitive — points and advice
     ;; on any function name. Kernel floor because peripherals stand on it.
     (:file "organism/hook")
     (:file "organism/evolve")
     (:file "session/lifecycle")
     ;; snapshot precedes checkpoint: the shadow-git store and its durable
     ;; capture fact are the mechanism the turn-tree navigation restores
     ;; through. Both precede session/turn, which hook captures and fold
     ;; visibility.
     ;; workspace-journal precedes snapshot: a capture asks it whether its
     ;; workspace moved before it walks.
     (:file "session/workspace-journal")
     (:file "session/snapshot")
     ;; scribe follows evolve and snapshot: the journal and the splice append
     ;; organism facts through heredity's owned path and ride snapshot's git
     ;; seam for the review diff. It precedes turn, whose eval snippet calls the
     ;; journal hook.
     (:file "organism/scribe")
     ;; provisional follows scribe and precedes cells: it defers the
     ;; scribe's own write for a definition that is running on the stack
     ;; that defined it, and holds the pristine snapshot cells takes
     ;; before the first layer file loads.
     (:file "organism/provisional")
     ;; cells: the one folder — load, snapshot, report. It follows
     ;; scribe, whose shipped-definition index answers which overridden
     ;; definitions changed underneath a layer.
     (:file "organism/cells")
     ;; knowledge after cells: a knowledge cell is a folder the loader
     ;; records and never loads, and the index reads the layer the scribe
     ;; writes.
     (:file "organism/knowledge")
     ;; made-cells follows knowledge: a made cell is a folder of kept code it lists
     (:file "organism/made-cells")
     ;; cell-move follows made-cells: what the layer kept, moved into one after the fact
     (:file "organism/cell-move")
     ;; cell-fold follows cell-move: a made cell's files folded into two
     (:file "organism/cell-fold")
     ;; cell-drift follows cell-move: what a made cell runs live that no file keeps
     (:file "organism/cell-drift")
     ;; upgrade: what a staged tree changes in this image, classified: reads
     ;; the scribe's definitions and the loader's residue rule, evaluates nothing.
     (:file "organism/upgrade")
     ;; background: the gateway kept running by the operating system — its
     ;; unit, its state, its verbs. It reads the store's owner verdict, and
     ;; precedes profile, whose delete turns a home's gateway off.
     (:file "gateway/background")
     ;; profiles read the store's owner verdict, the layer's git, the
     ;; installer's marker: after every one of them, before the launch.
     (:file "organism/profile")
     ;; launch after cells: the warm-image cache execs published images,
     ;; spawns its builder and dump child as fresh processes, and keys on
     ;; what the loader reads.
     (:file "organism/launch")
     ;; generation after launch: the self sealed -- a manifest of the folder
     ;; the keeper's trial child proved, written before its image is built.
     (:file "organism/generation")
     ;; heap images after generation: a saved heap is the organism kept as it
     ;; stood, beside the folder's generations; it disarms timers and keys the
     ;; folder as the launch cache does.
     (:file "organism/heap-image")
     ;; fork after generation: a way back lays generations whole
     ;; (BUILD-GENERATION) and asks them (TRIAL), a race's winner is HELD
     ;; (HOLD-DEFINITIONS); the escrow, the scribe and the unkept report ask
     ;; its fence about a fork's forms by name, at run time.
     (:file "organism/fork")
     ;; recall follows scribe: the model-facing log read defaults its session
     ;; scope to the ambient *scribe-session-id* the eval seam binds.
     (:file "session/recall")
     (:file "session/checkpoint")
     (:file "session/session")
     ;; provider precedes turn: the stream-part waist, lane registry, and
     ;; frozen-config structs are the layer the turn loop folds policy over.
     (:file "engine/provider")
     ;; provider-websocket follows provider: the WebSocket the walk asks before
     ;; its POST, for nodecode.ai's own chat lane.
     (:file "engine/provider-websocket")
     ;; engine/providers/ follows provider: one file per provider dialect, each written
     ;; in DEFINE-PROVIDER-LANE and registered into the registry provider owns.
     (:file "engine/providers/openai-completions")
     (:file "engine/providers/anthropic")
     (:file "engine/providers/google")
     (:file "engine/providers/openai-responses")
     ;; loop-guard follows the lanes and precedes turn: it reads the stream
     ;; parts every lane emits and signals the failure provider declares, and
     ;; turn's provider call watches each attempt through it.
     (:file "engine/loop-guard")
     ;; meter precedes context and turn: the running turn as a value -- what
     ;; it spent, the budget it runs under, the spend line a tool result
     ;; carries -- is the record RUN binds and the loop folds, the line the
     ;; history fold renders, and the budget exec's waits read.
     (:file "engine/meter")
     ;; context precedes turn: the context engine
     ;; (log->events->units->boundary->compiled context) is a pure layer
     ;; between provider's frozen structs and the loop's ambient-state freeze.
     (:file "engine/context")
     ;; Revisions reuse context units; the request loop publishes their working copy.
     (:file "engine/working-context")
     ;; image-fit precedes turn: every picture the turn stages is first
     ;; brought within what a provider takes -- decoded, shrunk and
     ;; re-encoded here.
     (:file "engine/image/image-fit")
     ;; webp follows image-fit: it decodes to the PIXELS image-fit shrinks,
     ;; named in *IMAGE-DECODERS* there for image/webp.
     (:file "engine/image/webp")
     ;; gif follows image-fit: it reads a GIF's first frame to the PIXELS
     ;; image-fit shrinks, named in *IMAGE-DECODERS* there for image/gif.
     (:file "engine/image/gif")
     ;; cache-warming precedes turn: a round arms its session's refresh
     (:file "engine/cache-warming")
     (:file "engine/turn")
     ;; shell precedes exec: the grammar of what (sh ...) runs — a command
     ;; string as its simple commands, each with words, redirects and the
     ;; substitution mark — is one pure authority, read by exec's read-only
     ;; classifier and by activity's transcript words.
     (:file "engine/shell")
     ;; exec follows turn: the background-shell registry registers its tools
     ;; through turn's *tools* seam, and its pure band-preview material is
     ;; consumed by ui and client.
     (:file "engine/exec")
     ;; activity follows exec: the words a tool call's transcript card, the
     ;; live bar and the roster say, read from the snippet and the receipts its
     ;; verbs stamp; ui, client and agents consume it.
     (:file "engine/tool-summary")
     ;; term: the terminal core — the message vocabulary and model protocol,
     ;; the width table, the cell painter, the tty and its modes, the byte
     ;; decoder, kitty graphics, the renderer, the program loop. It precedes
     ;; tui: theme measures through its width table and ui runs its loop.





     (:file "term/image")



     ;; theme precedes ui: the design system (palette, wrap, gutters) is pure
     ;; material the display policy consumes.

     ;; editor follows theme: the composer's editing engine wraps through
     ;; BREAK-FRAGMENTS and measures through TEXT-DISPLAY-WIDTH, theme's
     ;; authorities; ui constructs it and paints its rows.

     ;; slash precedes ui: the command catalog/parser is pure material both
     ;; shells consume; the execution methods live with the shells.
     (:file "tui/slash")
     ;; keys precedes ui: dialog search, the keybind keymap, the composer
     ;; catalogs, and paste normalization are pure input material the update
     ;; function consults.
     (:file "tui/keys")
     ;; The shell, transcript to frame, in load order: transcript/ folds the
     ;; log into rows and lays them out; then the model, the composer, the
     ;; dialogs, the frame and view, and the entry point with the command line.



















     (:file "gateway/gateway")
     ;; One debugger boundary for raw, cell and product workers; gateway owns notices.

     ;; organism/cell: the cell composition DSL (STARTING/ON-STOP and
     ;; DEFINE-CELL). Its address is organism/ -- it is what one cell
     ;; declares about itself, beside the folder loader -- and its load
     ;; position is here, after gateway: the declaration composes
     ;; REGISTER-COMMAND and UNREGISTER-EXTENSION, which gateway owns.
     (:file "organism/cell-dsl")
     ;; activity: which sessions are running a turn right now, projected for
     ;; the shells -- it folds the frames PUBLISH-EVENT lets out.
     (:file "gateway/activity")
     ;; notify: a desktop notice when a turn ends, the second reader of the
     ;; frames PUBLISH-EVENT lets out.
     (:file "gateway/notify")
     (:file "gateway/questions")
     (:file "gateway/health")
     ;; The shell's gateway client, in load order: the WebSocket model and its
     ;; update, the organism it fronts, the slash commands it runs
     ;; (tui/commands/), and the sessions it lists and attaches to.
















     ;; rpc: `nodecode rpc', a program's shell -- the gateway's commands on
     ;; its stdin, the gateway's frames on its stdout. After client: it
     ;; finds, starts and attaches to the organism the way a shell does.

     ;; acp: `nodecode acp', the organism as an Agent Client Protocol agent
     ;; on stdio. After rpc: it finds the organism as rpc does, and rides the
     ;; gateway's links and control routes as a shell does.

     ;; rows: a session's transcript folded here, by the shell's reducer, for
     ;; a client that renders and does not fold. After client: it folds with
     ;; APPLY-GATEWAY-EVENT and subscribes the way a shell does.

     (:file "gateway/lanes")
     ;; observe: where the time and money went -- one session's timeline
     ;; and the usage across sessions, folded from the facts the turn loop
     ;; records, for the web page; its routes are gateway routes.

     ;; files: a session's own folder for the web page's Files view --
     ;; listed, read, saved and added to, never past the folder; its route
     ;; is a gateway route.

     ;; update: a shipped release reaches the running organism -- staged
     ;; through the installer, classified, converged or restarted; the
     ;; verb, the route, the poller and the watcher. After client: the
     ;; watcher and the verb call the gateway the way a shell does.
     (:file "organism/update")
     ;; images after update: a saved heap names the build that saved it
     ;; (EFFECTIVE-VERSION) and boots only on that build
     (:file "organism/images")
     ;; image-save after images: the live save writes where images prepares
     ;; and seals what it dumped (heap-image.lisp's fork).
     (:file "organism/image-save")
     ;; setup follows client: the walk chains the shell's own dialogs
     ;; (provider/model/effort pickers) and the writers they already own.

     ;; settings: the declared sections read and written for the page's
     ;; Settings tab and the shell's /settings, a pasted secret kept in a
     ;; file of its own.
     (:file "gateway/settings")
     (:file "gateway/secrets")
     (:file "gateway/sandbox")
     ;; sheet: the canvas, inks, pointer targets and key-row line every
     ;; dialog in the middle of the frame paints and calls with.

     ;; The TUI's quick config knobs use the same typed config route as the page.

     ;; /gateway setup on the shell: a channel set up step by step on a
     ;; sheet, each finished step folded into a line, choices a checklist.

     ;; /generations: the history of the self, a sheet over the generations
     ;; routes (gateway.lisp), and the way back to a change in it.

     ;; control: the operator's own routes for the web page's Control pane --
     ;; how the organism runs, its log, its keys, its cells -- each a shell
     ;; over the owner a shell's verb already calls; its cell listing is
     ;; what the page and the shell's /cells both read.
     (:file "gateway/control")
     ;; /snapshot and /snapshots: the organism's heap kept, over control's save route.

     ;; /cells: every cell on a sheet over the cells routes (control.lisp),
     ;; the chosen one laid open beside the list.

     ;; status composes those readers; the shell and headless format one projection.

     ;; account login is a CLI child over the HTTP account-link contract and canonical config/key writers.

     ;; connection: the footer's green or red model name, one measured handshake a model pick
     ;; and the provider terms.

     ;; backup: this home kept whole and brought back as a profile -- the
     ;; store read through health's reader, the archive profile.lisp's shape.
     (:file "store/backup")
     (:file "idios-carried" :pathname "../idios/carried")
     (:file "idios-stubs" :pathname "../idios/stubs")
     (:file "idios-windows" :pathname "../idios/windows")
     (:file "idios-host" :pathname "../idios/host")
     ;; import: another coding agent's home brought into this one. Readers
     ;; per artifact shape (yaml, toml, shape), the conventions that say
     ;; which files to open (home), a plan of items, and each landed through
     ;; the seam that owns it -- the config and auth writers, the scribe --
     ;; then the verbs: /import and POST /api/import, which SERVE-GATEWAY
     ;; registers as it serves.












)))
  :in-order-to ((test-op (test-op "nodecode/test"))))

;;; DEFSYSTEM stores :version literally — a form there is refused as an
;;; invalid specifier — so the commit rides the declared version here, where
;;; loading this file (and every reload of it) recomputes it:
;;; `(asdf:component-version (asdf:find-system "nodecode"))' => "0.0.1+<commit>".

(let ((system (asdf:registered-system "nodecode")))
  (setf (asdf:component-version system)
        (nodecode-version (asdf:component-version system))))
