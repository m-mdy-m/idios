;;;; windows.lisp --- running inside the Windows sandbox.
;;;;
;;;; SPDX-License-Identifier: MIT
;;;; Written for IDIOS.
;;;;
;;;; In an AppContainer the process can open its own folders but cannot look at
;;;; the ones above them. SBCL's ENSURE-DIRECTORIES-EXIST checks every directory
;;;; from the drive root, takes C:\Users for missing and fails to create it.

(in-package #:nodecode.evolved)

(defun ensure-directories-from-leaf (original pathspec &key verbose (mode #o777))
  "Like ENSURE-DIRECTORIES-EXIST, searching upward from the wanted directory."
  (declare (ignore original verbose))
  (let* ((path (translate-logical-pathname (merge-pathnames pathspec)))
         (directory (pathname-directory path))
         (missing '()))
    (loop for depth from (length directory) above 1
          for prefix = (make-pathname :name nil :type nil :version nil
                                      :directory (subseq directory 0 depth)
                                      :defaults path)
          until (probe-file prefix)
          do (push prefix missing))
    (dolist (prefix missing)
      (sb-unix:unix-mkdir (sb-ext:native-namestring prefix :as-file t) mode))
    (values pathspec (and missing t))))

(defun enter-windows-sandbox ()
  (sb-ext:with-unlocked-packages (:common-lisp)
    (sb-int:encapsulate 'ensure-directories-exist 'sandbox
                        #'ensure-directories-from-leaf)))
