;;;; host.lisp --- one process: the gateway on a loopback port, and Nodecode's
;;;; line-delimited RPC on stdin/stdout.
;;;;
;;;; SPDX-License-Identifier: MIT
;;;; Written for IDIOS, after src/cli/rpc.lisp's RPC-MAIN, which instead starts
;;;; a second `nodecode serve' process.

(in-package #:nodecode.evolved)

(defun host-rpc (session-id &key cursor store-path)
  "Own the store at STORE-PATH, serve it, and carry RPC lines for SESSION-ID
until stdin ends."
  (let ((output *standard-output*)
        (*standard-output* *error-output*)
        (path (merge-pathnames (or store-path nlk::*default-store-path*))))
    (install-raw-text-reader)
    (nlk:publish-home)
    (nlk:boot-cells :spawn nil)
    (multiple-value-bind (sid token)
        (boot-owned-organism :session-id session-id :store-path path)
      (unwind-protect
           (let ((port (start-gateway :port 0 :operator-token token)))
             (run-rpc :port port :token token :session-id sid :cursor cursor
                      :output output))
        (ignore-errors (stop-gateway))
        (ignore-errors (nlk:close-store))))))

(defun host-main ()
  "rpc SESSION-ID [--cursor N] [--store PATH], as `nodecode rpc' takes it."
  #+win32 (enter-windows-sandbox)
  (handler-case
      (destructuring-bind (&optional verb session-id &rest options)
          (uiop:command-line-arguments)
        (unless (and (equal verb "rpc") session-id)
          (error "usage: rpc SESSION-ID [--cursor N] [--store PATH]"))
        (let ((cursor (cadr (member "--cursor" options :test #'string=)))
              (store (cadr (member "--store" options :test #'string=))))
          (host-rpc session-id
                    :cursor (and cursor (parse-integer cursor))
                    :store-path store))
        (uiop:finish-outputs)
        (uiop:quit 0))
    (error (condition)
      (format *error-output* "~&nodecode-core: ~a~%" condition)
      (uiop:finish-outputs)
      (uiop:quit 1 nil))))
