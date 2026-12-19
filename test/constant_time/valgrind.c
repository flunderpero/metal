// A program makes requests to valgrind through macros. They expand to a
// special sequence of instructions, so only C can make these requests.
// Outside valgrind the instructions do nothing.
#include <stddef.h>
#include <valgrind/memcheck.h>

void valgrind_make_mem_undefined(void *p, size_t n) { VALGRIND_MAKE_MEM_UNDEFINED(p, n); }

void valgrind_make_mem_defined(void *p, size_t n) { VALGRIND_MAKE_MEM_DEFINED(p, n); }

long valgrind_count_errors(void) { return (long)VALGRIND_COUNT_ERRORS; }

long running_on_valgrind(void) { return (long)RUNNING_ON_VALGRIND; }
