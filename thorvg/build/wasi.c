// What zig's C library for WASI leaves out and ThorVG links to.

// The exception longjmp throws, which clang gives a pointer to what it
// carries.
__asm__(".globl __c_longjmp\n"
        ".tagtype __c_longjmp i32\n"
        "__c_longjmp:\n");

// Registers what to run as a thread ends. There is one thread, and it ends
// with the memory it would tidy.
int __cxa_thread_atexit(void (*destroy)(void *), void *object, void *library)
{
    return 0;
}
