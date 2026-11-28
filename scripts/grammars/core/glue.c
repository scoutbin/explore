// explore-owned entry points compiled into the tree-sitter core module.
// The host calls these instead of the raw ts_* API for everything that would
// otherwise need many round trips or struct passing across the wasm boundary.
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <tree_sitter/api.h>

#define GLUE_VERSION 5
#define EXPORT(name) __attribute__((export_name(#name)))

// One record per capture, laid out as nine little-endian u32 values.
// match is the sequential index of the match within one run.
typedef struct {
  uint32_t match;
  uint32_t pattern;
  uint32_t capture;
  uint32_t start_byte;
  uint32_t end_byte;
  uint32_t start_row;
  uint32_t start_col;
  uint32_t end_row;
  uint32_t end_col;
} CaptureRecord;

// One record per node of a tree walk, laid out as five little-endian u32 values.
typedef struct {
  uint32_t symbol;
  uint32_t named;
  uint32_t depth;
  uint32_t start_byte;
  uint32_t end_byte;
} NodeRecord;

// The host sets this word to stop a parse or a query run that is in progress. Both
// check it through tree-sitter's progress callbacks, so the module needs no imports.
static volatile uint32_t cancel_requested;

static TSParser *parser;
static TSQueryCursor *cursor;

// Side modules import these libc symbols. Both trap, so a failed assertion or abort
// ends the call without any host support.
EXPORT(abort) void abort(void) { __builtin_trap(); }

EXPORT(__assert_fail)
void __assert_fail(const char *expr, const char *file, uint32_t line, const char *func) {
  __builtin_trap();
}

EXPORT(explore_cancel_word) uint32_t *explore_cancel_word(void) { return (uint32_t *)&cancel_requested; }

EXPORT(explore_glue_version) int32_t explore_glue_version(void) { return GLUE_VERSION; }

// Grammar ABI versions this core can load, and the version a grammar was built for.
EXPORT(explore_abi_min) int32_t explore_abi_min(void) { return TREE_SITTER_MIN_COMPATIBLE_LANGUAGE_VERSION; }
EXPORT(explore_abi_max) int32_t explore_abi_max(void) { return TREE_SITTER_LANGUAGE_VERSION; }
EXPORT(explore_language_abi) int32_t explore_language_abi(const TSLanguage *lang) {
  return ts_language_abi_version(lang);
}

// Grows the indirect function table by n empty slots and returns the old size, or -1.
EXPORT(explore_table_grow) int32_t explore_table_grow(int32_t n) {
  int32_t old;
  __asm__ volatile(
      ".tabletype __indirect_function_table, funcref\n"
      "ref.null_func\n"
      "local.get %1\n"
      "table.grow __indirect_function_table\n"
      "local.set %0\n"
      : "=r"(old)
      : "r"(n));
  return old;
}

// Zeroed memory for side-module data and bss. Returns NULL when it cannot be satisfied.
EXPORT(explore_alloc) void *explore_alloc(uint32_t size, uint32_t align) {
  void *ptr = aligned_alloc(align < sizeof(void *) ? sizeof(void *) : align, size);
  if (ptr) memset(ptr, 0, size);
  return ptr;
}

EXPORT(explore_free) void explore_free(void *ptr) { free(ptr); }

static bool parse_progress(TSParseState *state) { return cancel_requested != 0; }

static bool query_progress(TSQueryCursorState *state) { return cancel_requested != 0; }

typedef struct {
  const char *src;
  uint32_t len;
} Source;

static const char *read_source(void *payload, uint32_t byte, TSPoint position, uint32_t *bytes_read) {
  const Source *source = payload;
  *bytes_read = byte < source->len ? source->len - byte : 0;
  return source->src + (byte < source->len ? byte : 0);
}

// Parses src with a reused parser, so no state leaks from one call to the next.
// Returns NULL when the parse fails or is cancelled.
EXPORT(explore_parse)
TSTree *explore_parse(const TSLanguage *lang, const char *src, uint32_t len) {
  if (!parser && !(parser = ts_parser_new())) return NULL;
  if (!ts_parser_set_language(parser, lang)) return NULL;
  Source source = {src, len};
  TSInput input = {&source, read_source, TSInputEncodingUTF8, NULL};
  TSParseOptions options = {NULL, parse_progress};
  TSTree *tree = ts_parser_parse_with_options(parser, NULL, input, options);
  ts_parser_reset(parser);
  return tree;
}

EXPORT(explore_tree_has_error) int32_t explore_tree_has_error(const TSTree *tree) {
  return ts_node_has_error(ts_tree_root_node(tree));
}

// Writes every node of the tree in pre-order as NodeRecords, anonymous nodes included.
// Returns the number of records, or minus the number needed when out_cap (counted in
// records) is too small. The caller retries with a larger buffer.
// Returns INT32_MIN + 1 when the walk was cancelled.
EXPORT(explore_tree_nodes)
int32_t explore_tree_nodes(const TSTree *tree, NodeRecord *out, uint32_t out_cap) {
  TSTreeCursor cur = ts_tree_cursor_new(ts_tree_root_node(tree));
  uint32_t count = 0, depth = 0;
  for (;;) {
    if (cancel_requested) {
      ts_tree_cursor_delete(&cur);
      return INT32_MIN + 1;
    }
    if (count < out_cap) {
      TSNode node = ts_tree_cursor_current_node(&cur);
      out[count] = (NodeRecord){
          ts_node_symbol(node), ts_node_is_named(node), depth,
          ts_node_start_byte(node), ts_node_end_byte(node)};
    }
    count++;
    if (ts_tree_cursor_goto_first_child(&cur)) {
      depth++;
      continue;
    }
    while (!ts_tree_cursor_goto_next_sibling(&cur)) {
      if (!ts_tree_cursor_goto_parent(&cur)) {
        ts_tree_cursor_delete(&cur);
        return count <= out_cap ? (int32_t)count : -(int32_t)count;
      }
      depth--;
    }
  }
}

// The name of a node type: the kind of a named node, the text of an anonymous one.
// It is not NUL-terminated; its length is written to len.
EXPORT(explore_symbol_name)
const char *explore_symbol_name(const TSLanguage *lang, uint32_t symbol, uint32_t *len) {
  const char *name = ts_language_symbol_name(lang, (TSSymbol)symbol);
  *len = name ? (uint32_t)strlen(name) : 0;
  return name;
}

EXPORT(explore_tree_delete) void explore_tree_delete(TSTree *tree) { ts_tree_delete(tree); }

// Compiles a query. On failure returns NULL and fills the error offset and type.
EXPORT(explore_query_new)
TSQuery *explore_query_new(
    const TSLanguage *lang, const char *src, uint32_t len,
    uint32_t *err_offset, uint32_t *err_type) {
  TSQueryError error = TSQueryErrorNone;
  TSQuery *query = ts_query_new(lang, src, len, err_offset, &error);
  *err_type = error;
  return query;
}

EXPORT(explore_query_capture_count) uint32_t explore_query_capture_count(const TSQuery *query) {
  return ts_query_capture_count(query);
}

// The capture name is not NUL-terminated; its length is written to len.
EXPORT(explore_query_capture_name)
const char *explore_query_capture_name(const TSQuery *query, uint32_t id, uint32_t *len) {
  return ts_query_capture_name_for_id(query, id, len);
}

EXPORT(explore_query_pattern_count) uint32_t explore_query_pattern_count(const TSQuery *query) {
  return ts_query_pattern_count(query);
}

EXPORT(explore_query_pattern_start) uint32_t explore_query_pattern_start(const TSQuery *query, uint32_t pattern) {
  return ts_query_start_byte_for_pattern(query, pattern);
}

// The predicate steps of a pattern as TSQueryPredicateStep records: two little-endian
// u32 values each, a type (0 done, 1 capture, 2 string) and a capture index or string id.
// The step count is written to n.
EXPORT(explore_query_predicate_steps)
const TSQueryPredicateStep *explore_query_predicate_steps(const TSQuery *query, uint32_t pattern, uint32_t *n) {
  return ts_query_predicates_for_pattern(query, pattern, n);
}

EXPORT(explore_query_string_count) uint32_t explore_query_string_count(const TSQuery *query) {
  return ts_query_string_count(query);
}

// The string is not NUL-terminated; its length is written to len.
EXPORT(explore_query_string)
const char *explore_query_string(const TSQuery *query, uint32_t id, uint32_t *len) {
  return ts_query_string_value_for_id(query, id, len);
}

EXPORT(explore_query_delete) void explore_query_delete(TSQuery *query) { ts_query_delete(query); }

// Writes the captures of every match, in match order, as CaptureRecords.
// Returns the number of records, or minus the number needed when out_cap
// (counted in records) is too small. The caller retries with a larger buffer.
// Returns INT32_MIN + 1 when the run was cancelled.
EXPORT(explore_query_run)
int32_t explore_query_run(
    const TSTree *tree, const TSQuery *query, CaptureRecord *out, uint32_t out_cap) {
  if (!cursor && !(cursor = ts_query_cursor_new())) return INT32_MIN;
  TSQueryCursorOptions options = {NULL, query_progress};
  ts_query_cursor_exec_with_options(cursor, query, ts_tree_root_node(tree), &options);

  uint32_t count = 0, match_id = 0;
  TSQueryMatch match;
  for (; ts_query_cursor_next_match(cursor, &match); match_id++) {
    for (uint16_t i = 0; i < match.capture_count; i++) {
      if (count < out_cap) {
        TSNode node = match.captures[i].node;
        TSPoint start = ts_node_start_point(node);
        TSPoint end = ts_node_end_point(node);
        out[count] = (CaptureRecord){
            match_id, match.pattern_index, match.captures[i].index,
            ts_node_start_byte(node), ts_node_end_byte(node),
            start.row, start.column, end.row, end.column};
      }
      count++;
    }
  }
  if (cancel_requested) return INT32_MIN + 1;
  return count <= out_cap ? (int32_t)count : -(int32_t)count;
}
