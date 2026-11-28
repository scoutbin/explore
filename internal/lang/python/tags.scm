; explore's symbol query for Python. A definition that two patterns match keeps the one
; listed last, so the decorated and method forms below refine the plain ones. @body is
; the colon that opens the body: the signature then ends before it, and a comment
; between the colon and the first statement stays out of the signature.

(function_definition
  name: (identifier) @name
  ":" @body) @definition.function

(class_definition
  name: (identifier) @name
  ":" @body) @definition.class

(class_definition
  body: (block
    (function_definition
      name: (identifier) @name
      ":" @body) @definition.method))

(decorated_definition
  definition: (function_definition
    name: (identifier) @name
    ":" @body)) @definition.function

(decorated_definition
  definition: (class_definition
    name: (identifier) @name
    ":" @body)) @definition.class

(class_definition
  body: (block
    (decorated_definition
      definition: (function_definition
        name: (identifier) @name
        ":" @body)) @definition.method))

(module
  (expression_statement
    (assignment left: (identifier) @name)) @definition.variable)

((module
  (expression_statement
    (assignment left: (identifier) @name)) @definition.constant)
  (#match? @name "^[A-Z][A-Z0-9_]*$"))

(class_definition
  body: (block
    (expression_statement
      (assignment left: (identifier) @name)) @definition.field))

((class_definition
  body: (block
    (expression_statement
      (assignment left: (identifier) @name)) @definition.constant))
  (#match? @name "^[A-Z][A-Z0-9_]*$"))

(module
  (type_alias_statement
    left: (type (identifier) @name)) @definition.type)

(function_definition
  body: (block . (expression_statement (string) @doc)))

(class_definition
  body: (block . (expression_statement (string) @doc)))

(import_statement
  name: [
    (dotted_name) @import
    (aliased_import name: (dotted_name) @import)
  ])

(import_from_statement
  module_name: [
    (dotted_name)
    (relative_import)
  ] @import)

(call
  function: [
    (identifier) @name
    (attribute attribute: (identifier) @name)
  ]) @reference.call
