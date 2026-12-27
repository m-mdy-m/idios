;;;; Specials the kept files bind before upstream would define them.
;;;;
;;;; SPDX-License-Identifier: MIT
;;;; Copyright 2025-2026 Nodecode AI (see ../LICENSE).
;;;; Copied form for form from upstream files that are not vendored.
;;;; Generated once; see ../UPSTREAM.md.

(in-package #:nodecode.evolved)

;;; from src/cli/entry.lisp
(defvar *active-tui-program* nil
  "The live program, if any.")

;;; from src/cli/entry.lisp
(defvar *system-notice-hook* nil
  "Optional (lambda (text error-p)) for tests; also invoked when a program
is live so the same path is observable without draining the program's mailbox.")

;;; from src/cli/entry.lisp
(defvar *sandbox-plan* nil
  "In a sandboxed shell, what spawning its jailed organism takes:
(:SRT PROGRAM :SETTINGS PATH :SOCKET PATH :PORT N :RUN DIRECTORY), written by
SANDBOX-LAUNCH-PREFLIGHT; NIL everywhere else.")

;;; from src/cli/entry.lisp
(defvar *sandboxed-shell* nil
  "True in a shell whose organism runs jailed: it keeps the code it booted
with and evaluates nothing the organism loads.")

;;; from src/client/client-boot.lisp
(defvar *fronted* nil
  "True in an organism a shell started and holds by its stdin.")

;;; from src/client/client-session.lisp
(defvar *gateway-run* nil
  "T in the process `nodecode gateway run' serves: the one the home's unit
runs, and brings back on `current' from any exit.")

;;; from src/tui/commands/dispatch.lisp
(defvar *serving* nil
  "T in the process SERVE-ORGANISM-CANDIDATE serves from: the one a stop's
deadline (SERVE-NEXT) and SIGTERM may end.")

;;; from src/tui/commands/models.lisp
(defparameter +connect-pinned-providers+
  '(("anthropic" . "console.anthropic.com/settings/keys")
    ("openai" . "platform.openai.com/api-keys")
    ("openrouter" . "openrouter.ai/settings/keys")
    ("google" . "aistudio.google.com/apikey")
    ("deepseek" . "platform.deepseek.com/api_keys")
    ("moonshotai" . "platform.moonshot.ai/console/api-keys")
    ("zai" . "z.ai/manage-apikey/apikey-list"))
  "The providers the /models list opens on, in this order, each with the
page that makes its API key; the rest follow by name.")

;;; The CLI verb table is not vendored; the control routes read it.
(defvar *launch-verbs* nil)
