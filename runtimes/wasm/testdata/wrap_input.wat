(module
  (import "wasi_snapshot_preview1" "fd_read"
    (func $fd_read (param i32 i32 i32 i32) (result i32)))
  (import "wasi_snapshot_preview1" "fd_write"
    (func $fd_write (param i32 i32 i32 i32) (result i32)))

  (memory (export "memory") 1)

  ;; Static JSON wrapper pieces. The input buffer starts at offset 1024.
  (data (i32.const 512) "{\"input\":")
  (data (i32.const 600) "}")

  (func $_start (export "_start")
    (local $n i32)

    ;; Write the JSON object prefix: {"input":
    (i32.store (i32.const 0) (i32.const 512))
    (i32.store (i32.const 4) (i32.const 9))
    (drop (call $fd_write
      (i32.const 1)
      (i32.const 0)
      (i32.const 1)
      (i32.const 12)))

    ;; Copy stdin to stdout in chunks until EOF. Since stdin is guaranteed to
    ;; be one JSON value, wrapping it between the prefix and suffix produces
    ;; a valid JSON object.
    (block $done
      (loop $again
        ;; stdin iovec: input buffer at 1024, up to 4096 bytes.
        (i32.store (i32.const 0) (i32.const 1024))
        (i32.store (i32.const 4) (i32.const 4096))
        (drop (call $fd_read
          (i32.const 0)
          (i32.const 0)
          (i32.const 1)
          (i32.const 8)))

        (local.set $n (i32.load (i32.const 8)))
        (br_if $done (i32.eqz (local.get $n)))

        ;; stdout iovec: same bytes read into the input buffer.
        (i32.store (i32.const 0) (i32.const 1024))
        (i32.store (i32.const 4) (local.get $n))
        (drop (call $fd_write
          (i32.const 1)
          (i32.const 0)
          (i32.const 1)
          (i32.const 12)))
        (br $again)))

    ;; Write the closing brace.
    (i32.store (i32.const 0) (i32.const 600))
    (i32.store (i32.const 4) (i32.const 1))
    (drop (call $fd_write
      (i32.const 1)
      (i32.const 0)
      (i32.const 1)
      (i32.const 12)))
  )
)
