; explore's symbol query for Bash. A definition that two patterns match keeps the one
; listed last, so the readonly forms follow the plain assignment. References are all
; commands but source: a query cannot tell the functions of a file from other commands.

(function_definition
  name: (word) @name
  body: (_) @body) @definition.function

(program
  [
    (variable_assignment name: (variable_name) @name) @definition.variable
    (declaration_command
      (variable_assignment name: (variable_name) @name) @definition.variable)
  ])

(program
  (declaration_command
    "readonly"
    (variable_assignment name: (variable_name) @name) @definition.constant))

(program
  ((declaration_command
    (word) @_flag
    (variable_assignment name: (variable_name) @name) @definition.constant)
    (#match? @_flag "^-[a-zA-Z]*r")))

((command
  name: (command_name (word) @_source)
  .
  argument: (_) @import)
  (#any-of? @_source "source" "."))

((command
  name: (command_name (word) @name)) @reference.call
  (#not-match? @name "^(source|\\.)$"))
