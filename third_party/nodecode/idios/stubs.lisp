;;;; Entry points of features that are not vendored (terminal UI, web page
;;;; views, slash commands, import from other agents, heap images).
;;;;
;;;; SPDX-License-Identifier: MIT
;;;; Written for IDIOS.
;;;;
;;;; The kept upstream files still name these. Teardown ones do nothing; the
;;;; rest refuse, so a route that needs one fails loudly instead of pretending.

(in-package #:nodecode.evolved)

(defun not-vendored (&rest ignored)
  (declare (ignore ignored))
  (error "this feature is not part of the Nodecode core vendored into IDIOS"))

(macrolet ((refuse (&rest names)
             `(progn ,@(loop for name in names
                             collect `(setf (fdefinition ',name) #'not-vendored))))
           (ignore-call (&rest names)
             `(progn ,@(loop for name in names
                             collect `(defun ,name (&rest ignored)
                                        (declare (ignore ignored))
                                        nil)))))
  (refuse slash slash-catalog session-markdown open-rows-view apply-event
          download-answer folder-query markdown-file-name terminal-answer print-answer-and-quit
          serve-next serve-image serve-switch notice-off-loop
          nodecode.import:import-route)
  (ignore-call frequent-models-json close-rows-views close-session-rows-views session-rows-links
               model-choices prompt-history usage-meter-text provider-turn-refusal
               nodecode.import:start-watch nodecode.import:stop-watch
               ;; IDIOS owns releases: the core must never update itself or
               ;; build launch images behind the host's back.
               start-update-poller nodecode.kernel::start-launch-image-keeper))
