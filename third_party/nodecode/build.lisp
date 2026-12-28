;;;; build.lisp --- dump the vendored core to one executable.
;;;;
;;;;   sbcl --dynamic-space-size 4096 --non-interactive --load build.lisp
;;;;
;;;; Needs Quicklisp (or any ASDF source registry that has the dependencies of
;;;; nodecode.asd). NODECODE_CORE_OUT names the executable.

(require :asdf)
(require :sb-introspect)

(let ((quicklisp (merge-pathnames "quicklisp/setup.lisp" (user-homedir-pathname))))
  (when (probe-file quicklisp) (load quicklisp)))

(push (make-pathname :name nil :type nil :defaults *load-truename*)
      asdf:*central-registry*)

(defparameter *quicklisp-dist*
  "http://beta.quicklisp.org/dist/quicklisp/2026-01-01/distinfo.txt"
  "The dist upstream resolves its dependencies from.")

(when (find-package :ql-dist)
  (let ((installed (uiop:symbol-call :ql-dist :find-dist "quicklisp")))
    (unless (and installed (equal (uiop:symbol-call :ql-dist :version installed) "2026-01-01"))
      (uiop:symbol-call :ql-dist :install-dist *quicklisp-dist* :replace t :prompt nil))))

(if (find-package :ql)
    (funcall (intern "QUICKLOAD" :ql) "nodecode")
    (asdf:load-system "nodecode"))

(sb-ext:save-lisp-and-die
 (or (uiop:getenv "NODECODE_CORE_OUT")
     #+win32 "nodecode-core.exe" #-win32 "nodecode-core")
 :executable t
 :save-runtime-options t
 :toplevel (lambda () (funcall (intern "HOST-MAIN" "NODECODE.EVOLVED"))))
