package concurrency

// ThreadLocalMacro - RECH_THREAD_LOCAL: поточно-локальная переменная. GCC и
// clang (в том числе MinGW на Windows) - "__thread"; "__declspec(thread)" -
// только MSVC: MinGW GCC его не понимает и молча делает переменную общей на
// все потоки (стек перехвата исключений одного потока виден другому).
// Под #ifndef - определение подключается в несколько мест рантайма.
const ThreadLocalMacro = `#ifndef RECH_THREAD_LOCAL
#if defined(_MSC_VER)
#define RECH_THREAD_LOCAL __declspec(thread)
#else
#define RECH_THREAD_LOCAL __thread
#endif
#endif
`
