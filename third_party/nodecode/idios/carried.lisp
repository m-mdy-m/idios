;;;; Pure helpers and the few client calls the host needs.
;;;;
;;;; SPDX-License-Identifier: MIT
;;;; Copyright 2025-2026 Nodecode AI (see ../LICENSE).
;;;; Copied form for form from upstream files that are not vendored.
;;;; Generated once; see ../UPSTREAM.md.

(in-package #:nodecode.evolved)

;;; from src/tui/theme.lisp
(defun blank-char-p (ch)
  "Whether CH is one of the blanks NLK:TRIMMED strips: space, tab, CR, LF."
  (member ch '(#\Space #\Tab #\Return #\Newline)))

;;; from src/tui/theme.lisp
(defun control-codepoint-p (code)
  "Whether CODE is one the renderer or the terminal reads as control rather
than paints: C0 minus tab (the compositor paints tab as one space cell),
DEL, and C1."
  ;; Newline is control here too — a row is one line by contract, and a
  ;; newline inside one shifts every row below it.
  (declare (type (integer 0 #x10FFFF) code))
  (or (and (< code 32) (/= code 9))
      (= code 127)
      (<= #x80 code #x9F)))

;;; from src/tui/theme.lisp
(defun display-glyph (ch &aux (code (char-code ch)))
  "The glyph painted for CH: CH itself, or a control codepoint's Control
Picture — U+2400+code for C0, U+2421 for DEL, U+2426 (substitute form two,
the block's one generic symbol; C1 has no pictures of its own) for C1."
  ;; The pictures are East-Asian-narrow, so width 1 on every terminal.
  (cond ((not (control-codepoint-p code)) ch)
        ((< code 32) (code-char (+ #x2400 code)))
        ((= code 127) (code-char #x2421))
        (t (code-char #x2426))))

;;; from src/tui/fact-block.lisp
(defun cell-label (name)
  "A folder name as a list of them says it, on the home screen or in setup:
the shipped `nodecode-` prefix is noise once five of them line up."
  (if (and (> (length name) 9) (uiop:string-prefix-p "nodecode-" name))
      (subseq name 9)
      name))

;;; from src/tui/commands/tree.lisp
(defun checkpoint-row-excerpt (text)
  "TEXT's first line cut at 48 columns — the /tree row's excerpt of a prompt
or of a tool command — and \"\" for anything that is not a string."
  (if (stringp text)
      (subseq text 0 (min (or (position #\Newline text) (length text)) 48))
      ""))

;;; from src/tui/connection.lisp
(defun connection-endpoint (provider model)
  "The URL a turn on PROVIDER's MODEL dials (EFFECTIVE-ENDPOINT's rule), else its base: the host
is what the check measures. NIL when nothing names one."
  (or (ignore-errors (lane-endpoint provider (resolve-model-lane provider model)))
      (ignore-errors (provider-endpoint provider))
      (ignore-errors (provider-base-url provider))))

;;; from src/tui/transcript/ingest.lisp
(defun context-occupancy-tokens (usage)
  "Prompt tokens the newest provider round placed in the context window:
input + cache reads + cache creation (the Zig contextUsedTokens rule)."
  ;; Cache-creation tokens are prompt tokens too — providers report them
  ;; disjoint from input, but they occupy the window all the same.
  (+ (or (getf usage :input) 0)
     (or (getf usage :cached) 0)
     (or (getf usage :cache-write) 0)))

;;; from src/tui/transcript/ingest.lisp
(defun since-ms (start &optional (now (get-internal-real-time)))
  "Milliseconds from the internal-time stamp START to NOW, never negative."
  ;; What every live clock in this shell measures: a stamp taken on one frame
  ;; against the frame asking. The durable clocks are ISO-8601-MS's instead —
  ;; elapsed there is the difference between two logged facts.
  (max 0 (truncate (* 1000 (- now start)) internal-time-units-per-second)))

;;; from src/tui/frame.lisp
(defun format-occupancy-percent (used window)
  "Window occupancy as a tenth-precision percent, half-up."
  ;; Whole percent is too coarse for the header: a 1.5k prompt against a 200k
  ;; window is 0.75%, which floors to a flat `0%` — indistinguishable from an
  ;; empty window — and every prompt below 2k reads the same. The tenth keeps
  ;; the early session moving. Capped at 999.9% so a mis-sized window cannot
  ;; widen the lane.
  (if (or (null window) (zerop window))
      "100.0%"
      (let ((tenths (min 9999 (floor (+ (* used 1000) (floor window 2)) window))))
        (format nil "~d.~d%" (floor tenths 10) (mod tenths 10)))))

;;; from src/tui/frame.lisp
(defun format-token-count (value)
  "Compact token count (Zig FooterStatus.appendTokenCount, extended): plain
below 1000, tenth-precision k to a million, tenth-precision M past it, the
trailing .0 dropped."
  ;; The M tier exists for the header's bare-occupancy lane: a million-token
  ;; prompt spelled `1200k` reads as a count, `1.2M` reads as a window.
  (let ((value (or value 0)))
    (flet ((tenths-of (unit suffix &aux (tenths (floor (+ (* value 10) (floor unit 2)) unit)))
             (format nil "~d~@[.~d~]~a" (floor tenths 10)
                     (and (plusp (mod tenths 10)) (mod tenths 10)) suffix)))
      (cond ((< value 1000) (format nil "~d" value))
            ((< value 999950) (tenths-of 1000 "k"))
            (t (tenths-of 1000000 "M"))))))

;;; from src/tui/transcript/reduce.lisp
(defun stream-text-buffer (seed &optional (extra 256))
  "A fresh adjustable fill-pointer string holding SEED with room to grow —
the in-place append buffer streaming rows carry as their text."
  (let ((buf (make-array (max 128 (+ (length seed) extra))
                         :element-type 'character
                         :adjustable t :fill-pointer (length seed))))
    (replace buf seed)
    buf))

;;; from src/tui/commands/bare.lisp
(defun ask-row (label ask line &rest keys &key placeholder detail mark mark-tone key verb)
  "A dialog row whose Enter asks for one line of text under ASK, the label
the composer wears, then runs LINE with the text after it (ASK-LINE):
PLACEHOLDER what the empty field says, VERB the word Enter does there."
  (declare (ignore detail mark mark-tone key))
  (list* :label label
         :ask (list :label ask :line line :placeholder (or placeholder "") :verb (or verb ""))
         (loop for (name value) on keys by #'cddr
               unless (eq name :placeholder) append (list name value))))

;;; from src/tui/commands/bare.lisp
(defun run-row (label line &rest keys &key detail mark mark-tone key verb suffix)
  "A dialog row whose Enter runs LINE: LABEL what it says, KEYS the rest of
LIST-DIALOG's row vocabulary."
  (declare (ignore detail mark mark-tone key verb suffix))
  (list* :label label :run (list :enter line) keys))

;;; from src/cli/entry.lisp
(defun yes-answer-p (reply)
  "Whether REPLY, a line typed at a question, says yes."
  (and (stringp reply)
       (member (string-trim '(#\Space #\Tab #\Return) reply) '("y" "yes") :test #'string-equal)
       t))

;;; from src/cli/entry.lisp
(defun fresh-session-id ()
  "Return a new unique session identifier."
  ;; A session with no prior event log rows has no history: recall returns
  ;; nothing and fold-log finds nothing. The format matches the session
  ;; struct's own auto-generated id.
  (format nil "s-~36r" (random (expt 36 8) (make-random-state t))))

;;; from src/client/client-update.lisp
(define-error gateway-http-error (error)
    (status (code :initform nil) detail)
  (:report "Gateway HTTP ~d~@[ (~a)~]: ~a" status code detail))

;;; from src/client/client-update.lisp
(defun answer-text (answer)
  "What an organism's control op ANSWER says came of it, in words."
  (or (json-value answer :string "text") "the organism answered nothing"))

;;; from src/client/client-update.lisp
(defparameter +launch-target-refusals+ '("unknown_provider" "effort_unsupported")
  "The codes a session's create answers a target it cannot run on with, the
ones a start_turn refuses its target by (the gateway's TARGET-REFUSAL).")

;;; from src/client/client-update.lisp
(defun target-spec-p (target)
  "Whether TARGET, a plist (:PROVIDER :MODEL :EFFORT), holds a model only an
organism that reads the spec splits: a `PROVIDER/' prefix with no provider
named, or a `:EFFORT' suffix that names a rung with no effort named."
  (let ((model (getf target :model)))
    (and (stringp model)
         (or (and (null (getf target :provider)) (find #\/ model))
             (and (null (getf target :effort))
                  (let ((colon (position #\: model :from-end t)))
                    (and colon (effort-rank (subseq model (1+ colon))))))))))

;;; from src/tui/transcript/display.lisp
(defun workspace-directory ()
  "The shell's directory, without its trailing separator."
  (or *workspace-directory*
      (setf *workspace-directory*
            (string-right-trim "/\\" (uiop:native-namestring (uiop:getcwd))))))

;;; from src/client/client-update.lisp
(defun gateway-configured-operator-token ()
  "Resolve the local Gateway token without opening Gateway persistence: the
environment, the token BOOT-OWNED-ORGANISM materialized, the shared config."
  (or (some #'uiop:getenv '("NODECODE_GATEWAY_OPERATOR_TOKEN" "NODECODE_OPERATOR_TOKEN"))
      (with-open-file (stream (home "operator-token") :if-does-not-exist nil)
        (and stream (json-value (read-line stream nil nil) :text)))
      (ignore-errors (json-value (read-shared-config) :text "gateway" "operator_token"))))

;;; from src/client/client-update.lisp
(defun gateway-http-session-request (port method path body token
                                     &key (connect-timeout 5) (read-timeout 30) raw stream)
  "Call the Gateway HTTP control surface without opening its SQLite store.
RAW answers a 200 as octets; STREAM leaves a successful body open for its
caller. Both return headers. Refusals use the same closed, structured error lane."
  ;; NLK:HTTP answers every status, so each flows through the one
  ;; structured-error lane below. PORT NIL refuses
  ;; structurally before any dial: the shell paints before an endpoint exists,
  ;; and a control call from that window must read as the gateway being
  ;; unreachable, not as a malformed URL. CONNECT-TIMEOUT and READ-TIMEOUT
  ;; bound the call in seconds.
  (unless port
    (error 'gateway-http-error :status 503 :code "gateway_unreachable"
           :detail "no gateway endpoint is published yet"))
  (multiple-value-bind (response status headers)
      ;; Bounded, always: an endpoint that stops answering must cost a caller
      ;; seconds, never dexador's unbounded default read wait. The localhost
      ;; control connection is pooled; the save-hook guard in provider.lisp's
      ;; connection-reuse block keeps pooled sockets out of any dumped core.
      ;; The body is read as octets, the form the JSON reader walks: read as
      ;; text it was decoded to characters and encoded back before the walk.
      (nlk:http method (format nil "http://127.0.0.1:~d~a" port path)
                :headers `(("content-type" . "application/json")
                           ,@(and token `(("authorization" . ,(format nil "Bearer ~a" token)))))
                :content (if (hash-table-p body) (encode-json-object body) body)
                :connect-timeout connect-timeout :timeout read-timeout :pool t
                :binary t :stream stream)
    (when (and (or stream raw) (= status 200))
      (return-from gateway-http-session-request (values response headers)))
    (when (streamp response)
      (setf response (unwind-protect (nlk:body-text response)
                       (close response :abort t))))
    (let ((parsed (ignore-errors (nlk:decode-json response))))
      (unless (= status 200)
        (error 'gateway-http-error :status status
               :code (json-value parsed :any "error" "code")
               :detail (or (json-value parsed :any "error" "message")
                           (if (stringp response)
                               response
                               (and response (sb-ext:octets-to-string response :external-format :utf-8))))))
      ;; Object or array: list routes (/sessions)
      ;; answer a bare JSON array in the Zig lexicon. A decoded string is a
      ;; lisp vector too — exclude it, it is not a JSON collection.
      (unless (or (json-value parsed :object) (json-value parsed :array))
        (error 'gateway-http-error :status status :code "invalid_response"
               :detail "Gateway returned a non-object response"))
      parsed)))

;;; from src/client/client-update.lisp
(defun ensure-gateway-session (sid port token &key target on-refusal on-target)
  "Return SID when it exists; create exactly SID only on structured not-found."
  ;; TARGET, a plist (:PROVIDER :MODEL :EFFORT), rides the create: the
  ;; organism pins the new session alone to it, and ON-TARGET is handed the
  ;; plist it read. One it refuses is handed to ON-REFUSAL, the
  ;; GATEWAY-HTTP-ERROR saying why, and the session is created without it --
  ;; a shell needs a session to stand on, and nothing in it runs until a
  ;; target is settled. An organism whose create reads no target creates the
  ;; session unpinned; the first start_turn pins it then.
  (handler-case
      (prog1 sid
        (gateway-http-session-request port :get
                                      (format nil "/api/gateway/sessions/~a" sid)
                                      nil token))
    (gateway-http-error (lookup-error)
      (unless (and (= 404 (gateway-http-error-status lookup-error))
                   (equal "unknown_session" (gateway-http-error-code lookup-error)))
        (error lookup-error))
      (flet ((create (target)
               (gateway-http-session-request
                port :post "/api/gateway/sessions"
                ;; The shell's own folder: a gateway in another process
                ;; resolves an unstated one against its own.
                (json-object "session_id" sid
                             "title" "Lisp Gateway client"
                             "cwd" (workspace-directory)
                             (:getf target :opt "provider" "model" "effort"))
                token)))
        (let* ((refused nil)
               (created (handler-case (create target)
                          (gateway-http-error (refusal)
                            (unless (and target
                                         (member (gateway-http-error-code refusal)
                                                 +launch-target-refusals+
                                                 :test #'equal))
                              (error refusal))
                            (setf refused t)
                            (when on-refusal (funcall on-refusal refusal))
                            (create nil))))
               (read (gethash "target" created)))
          (unless (equal sid (gethash "session_id" created))
            (error 'gateway-http-error :status 200 :code "session_identity_mismatch"
                   :detail "Gateway created a different session id"))
          ;; The target as the organism read it goes to ON-TARGET, its
          ;; members apart. An organism that says none back read none: its
          ;; first start_turn takes the members word for word, so a spec only
          ;; a reader splits (`openai-codex/gpt-6.1-sol:high' with no
          ;; provider or effort of its own) would run as one model id on the
          ;; default's lane -- refused here instead, before anything runs.
          (cond ((or refused (null target)))
                ((hash-table-p read)
                 (when on-target
                   (funcall on-target (list :provider (gethash "provider" read)
                                            :model (gethash "model" read)
                                            :effort (gethash "effort" read)))))
                ((and on-refusal (target-spec-p target))
                 (funcall on-refusal
                          (make-condition 'gateway-http-error
                                          :status 200 :code "target_unread"
                                          :detail (format nil "this organism predates the PROVIDER/MODEL:EFFORT form (~a); name --provider and --effort apart, or update it"
                                                          (getf target :model))))))))
      sid)))

;;; from src/client/client-update.lisp
(defun organism-pid ()
  "The pid of the organism serving this home, as its store's lock testifies,
or NIL when none is running."
  (multiple-value-bind (verdict pid)
      (ignore-errors (nlk::store-death-verdict (nlk::home-store-path nlk:*home*)))
    (and (eq verdict :live) pid)))

;;; from src/client/client-update.lisp
(defun organism-port (&aux (state (ignore-errors (nlk:gateway-state))))
  "The port of the organism serving this home, or NIL when none is running."
  (and state (nlk:gateway-state-owner-port state)))

;;; from src/client/client-update.lisp
(defun gateway-supervises-p (store-path)
  "Whether this home's gateway is on and STORE-PATH is the store it serves:
then systemd, not a client, brings a dead owner back, and a clean stop is
a restart the gateway comes back from — not an organism left for a shell
to take. One file read (NLK:GATEWAY-INSTALLED-P); no process spawned."
  (and (equal (namestring (merge-pathnames store-path))
              (namestring (merge-pathnames nlk::*default-store-path*)))
       (nlk:gateway-installed-p)))

;;; from src/client/client-update.lisp
(defparameter *sync-keepalive-seconds* 5.0
  "Idle interval between client WS pings.")

;;; from src/client/client.lisp
(defun send-gateway-command (ws kind request &key command-id correlation-id)
  "Serialize and send one canonical command; return its identifiers."
  ;; A shell has no link (WS NIL) until its first attach, and a command from
  ;; that window is refused here. Without this, it would be handed on, and the
  ;; socket's send would answer `There is no applicable method ... (NIL ...)'.
  (unless ws (error 'gateway-not-connected))
  (let ((command (make-gateway-command
                  :kind kind
                  :command-id (or command-id (nlk:make-durable-id "command"))
                  :correlation-id (or correlation-id command-id
                                        (nlk:make-durable-id "correlation"))
                  :request (or request (make-hash-table :test #'equal)))))
    ;; Measured before it is written: a frame the gateway would refuse
    ;; never leaves this process (NLK:FRAME-TOO-LARGE, before any socket).
    (gateway-link-send ws (nlk:check-sync-frame-size (encode-client-command command)))
    (values command.command-id
            command.correlation-id)))

;;; from src/client/client.lisp
(defun send-subscribe (ws session-ids)
  "Send a typed set_session_subscriptions command."
  ;; The shell's pid rides it: the gateway's image section names each attached
  ;; shell with the process it runs in, so the model knows which shells a
  ;; definition evaluated there can reach (gateway.lisp IMAGE-LIVE-SECTIONS).
  ;; An entry is a session id, or (ID :LIVE-ONLY T) for a session whose live
  ;; frames alone are wanted -- the preview lane's follow, which holds its own
  ;; bounded history and asks the gateway for no replay -- or (ID :CURSOR N)
  ;; for one whose shell holds its log up to N, resumed past it.
  (send-gateway-command
   ws :set-session-subscriptions
   (json-object "subscriptions"
                (map 'vector
                     (lambda (entry &aux (options (and (consp entry) (rest entry))))
                       (json-object "session_id" (if (consp entry) (first entry) entry)
                                    (:getf options :opt "live_only" "cursor")))
                     session-ids)
                "pid" (sb-posix:getpid))))

;;; from src/client/client-boot.lisp
(defun gateway-client (port token)
  "A WebSocket client of the gateway at PORT, TOKEN its bearer when there is one."
  (wsd:make-client (format nil "ws://127.0.0.1:~d/gateway" port)
                   :additional-headers
                   (and token (list (cons "authorization" (format nil "Bearer ~a" token))))))

;;; from src/client/client-boot.lisp
(defun answer-gateway-challenge (ws frame mode token
                                 &optional (instance (format nil "sbcl-~d" (sb-posix:getpid))))
  "Answer the connect challenge FRAME on WS as this nodecode's MODE client
INSTANCE, TOKEN its operator token."
  (wsd:send ws (encode-gateway-connect (gethash "challenge_nonce" (nlk:sync-message-payload frame))
                                       "nodecode" *user-agent-version* mode (string-downcase (nlk:platform))
                                       instance :operator-token token)))

;;; from src/client/client-session.lisp
(defun boot-owned-organism (&key session-id store-path)
  "The ownership boot spine shared by the foreground and headless serve
entries: take the store's ownership lock, seed the session, and raise the
floor."
  ;; The folder already loaded in MAIN, so the image is the composed self by
  ;; the time the lock is taken. Returns (VALUES SESSION-ID OPERATOR-TOKEN).
  ;; Signals NLK::STORE-IN-USE, store and operator token untouched, when a
  ;; live process already owns it.
  (let ((sid (or session-id (fresh-session-id))))
    (nlk:open-store :path (or store-path nlk::*default-store-path*))
    (nlk:note-boot-phase "store-opened")
    ;; The token every local first-party surface shares, minted on first use,
    ;; and only once the lock is held: serves started together on a fresh home
    ;; each minted their own and wrote the file before the open's election,
    ;; and when a loser's write came last, the file no longer held the token
    ;; the winner served with, so every shell that read it was refused 401.
    (let ((token (or (gateway-configured-operator-token)
                     (let ((token (format nil "~(~{~2,'0x~}~)" (coerce (random-bytes 32) 'list))))
                       ;; The directory closes before the file exists, so no one else can
                       ;; open the token file while it is being written.
                       (write-secret-file (home "operator-token") token)
                       token))))
      (nlk:note-boot-phase "store-token")
      ;; The boot session is minted standing by: it becomes durable with the
      ;; first block, so a boot nobody spoke in leaves no session at all. The
      ;; floor engagement below names it as the boot that engaged, and lands
      ;; either way (an organism fact asserts nothing about the session).
      (nlk:standby-session :id sid)
      (nlk:engage-floor :session-id sid)
      (values sid token))))

;;; from src/cli/rpc.lisp
(defun rpc-command-text (line session-id)
  "LINE, one command a program wrote, as the client_command frame the gateway
reads: a command_id minted when LINE names none, its correlation_id the same,
and SESSION-ID for a command that names no session. A line the gateway would
refuse is a PROTOCOL-ERROR here, before it leaves."
  (let ((object (handler-case (nlk:decode-json line)
                  (error (condition)
                    (nlk::protocol-refuse :invalid-json "invalid JSON: ~a" condition)))))
    (nlk::protocol-object object "command")
    ;; A subscription is the one command with no identity (DECODE-COMMAND).
    (unless (equal "set_session_subscriptions" (gethash "type" object))
      (let ((id (or (json-value object :text "command_id") (nlk:make-durable-id "command"))))
        (setf (gethash "command_id" object) id)
        (unless (json-value object :text "correlation_id")
          (setf (gethash "correlation_id" object) id))))
    (let* ((command (nlk::decode-command object))
           (request (nlk:gateway-command-request command)))
      (unless (or (eq :set-session-subscriptions command.kind) (gethash "session_id" request))
        (setf (gethash "session_id" request) session-id))
      (nlk:check-sync-frame-size (nlk:encode-client-command command)))))

;;; from src/cli/rpc.lisp
(defparameter *rpc-attach-seconds* 30
  "How long the shell looks for an organism serving its store, and waits for
that gateway's handshake, before it gives up.")

;;; from src/cli/rpc.lisp
(define-error gateway-unreached (error) (port why)
  (:report "cannot reach the gateway on port ~d: ~a" port why)
  (:documentation "Nothing answered as a gateway on PORT before this shell
attached -- WHY, the dial's own words: the organism that published PORT went
between its sidecar's read and the dial, so another is looked for."))

;;; from src/cli/rpc.lisp
(defun run-rpc (&key port token session-id cursor (input *standard-input*) (output *standard-output*)
                     on-end)
  "Attach to the gateway at PORT as SESSION-ID's shell, resumed past CURSOR
when given, then carry INPUT's command lines to it (RPC-COMMAND-TEXT) and its
sync frames to OUTPUT, one a line, until INPUT ends (:EOF) or the gateway lets
go (why, a string), which ON-END, when given, is handed before the socket is
let go. A gateway gone before the attach is GATEWAY-UNREACHED, signalled
before anything reaches OUTPUT."
  ;; A line that is not a command answers on OUTPUT as the gateway answers a
  ;; frame it refuses, a sync_protocol_error, and the next line is read. The
  ;; handshake frames are this shell's own business and never reach OUTPUT.
  (handler-case (ensure-gateway-session session-id port token)
    ((or usocket:socket-error stream-error) (condition)
      (error 'gateway-unreached :port port :why condition)))
  (let ((ws (gateway-client port token))
        (lock (bt2:make-lock :name "rpc-output"))
        (attached nil)
        (ready (bt2:make-semaphore :name "rpc-attached"))
        (done (bt2:make-semaphore :name "rpc-done"))
        (outcome (list nil)))
    (labels ((end (why)
               ;; The first end is the outcome: the input's, or the socket's.
               (sb-ext:compare-and-swap (car outcome) nil why)
               (bt2:signal-semaphore ready)
               (bt2:signal-semaphore done))
             (say (text)
               (handler-case (bt2:with-lock-held (lock)
                               (write-line text output)
                               (finish-output output))
                 (error (condition) (end (format nil "stdout: ~a" condition))))))
      (wsd:on :message ws
              (lambda (message)
                (if attached
                    (say message)
                    (handler-case
                        (let ((frame (nlk:decode-sync-message message)))
                          (case (nlk:sync-message-type frame)
                            (:gateway-connect-challenge
                             (answer-gateway-challenge ws frame "rpc" token))
                            (:gateway-connect-ack
                             (setf attached t)
                             (send-subscribe ws (list (list session-id :cursor cursor)))
                             (bt2:signal-semaphore ready))
                            (:gateway-connect-rejected
                             (end (or (gethash "message" (nlk:sync-message-payload frame))
                                      "the gateway refused the connection")))))
                      (error (condition) (end (princ-to-string condition)))))))
      (wsd:on :close ws
              (lambda (&key reason &allow-other-keys)
                (let ((why (format nil "the gateway closed the connection~@[: ~a~]"
                                   (and (plusp (length reason)) reason))))
                  ;; Closed before the ack is an owner that went as this
                  ;; shell dialled it.
                  (end (if attached why (make-condition 'gateway-unreached :port port :why why))))))
      ;; Severed, not closed off its reader: from this thread a close waits
      ;; out the parked reader's interruption, half a second on every exit.
      (with-cleanup ((ignore-errors (nlk:sever-websocket ws)))
        (handler-case (wsd:start-connection ws)
          (error (condition) (end (make-condition 'gateway-unreached :port port :why condition))))
        (bt2:wait-on-semaphore ready :timeout *rpc-attach-seconds*)
        (unless (or attached (car outcome))
          (end "the gateway never answered the handshake"))
        (when (typep (car outcome) 'gateway-unreached)
          (error (car outcome)))
        (when attached
          (spawn "rpc-input"
            (loop for line = (handler-case (read-line input nil nil)
                               (error (condition) (end (format nil "stdin: ~a" condition)) nil))
                  while (and line (null (car outcome)))
                  do (let ((text (string-trim '(#\Space #\Tab #\Return) line)))
                       (when (plusp (length text))
                         (handler-case (wsd:send ws (rpc-command-text text session-id))
                           (nlk:protocol-error (condition)
                             (say (nlk::encode-sync-protocol-error
                                   (string-downcase (nlk:protocol-error-code condition))
                                   (nlk:protocol-error-message condition))))
                           (error (condition) (end (format nil "send: ~a" condition))))))
                  finally (end :eof))))
        ;; Parked for the connection's life, a ping each idle beat so the
        ;; gateway's read timeout never takes a quiet program for a dead one,
        ;; and a ping a dead socket refuses is the gateway's end.
        (loop until (bt2:wait-on-semaphore done :timeout *sync-keepalive-seconds*)
              do (handler-case (wsd:send-ping ws)
                   (error (condition) (end (format nil "the gateway is gone: ~a" condition)))))
        (when on-end (funcall on-end (car outcome)))
        (car outcome)))))
