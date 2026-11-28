; explore's symbol query for TypeScript. A definition that two patterns match keeps the
; one listed last, so a refinement follows the general pattern it narrows. @_export_decl
; and @_export_name feed the export rule: they mark the declaration of an export
; statement and the names of an export clause.

(function_declaration
  name: (identifier) @name
  body: (statement_block) @body) @definition.function

(generator_function_declaration
  name: (identifier) @name
  body: (statement_block) @body) @definition.function

(function_signature
  name: (identifier) @name) @definition.function

(class_declaration
  name: (type_identifier) @name
  body: (class_body) @body) @definition.class

(abstract_class_declaration
  name: (type_identifier) @name
  body: (class_body) @body) @definition.class

(class_body
  (method_definition
    name: [
      (property_identifier)
      (private_property_identifier)
    ] @name
    body: (statement_block) @body) @definition.method)

(class_body
  (method_signature
    name: (property_identifier) @name) @definition.method)

(class_body
  (abstract_method_signature
    name: (property_identifier) @name) @definition.method)

(class_body
  (public_field_definition
    name: [
      (property_identifier)
      (private_property_identifier)
    ] @name) @definition.field)

(class_body
  (public_field_definition
    name: [
      (property_identifier)
      (private_property_identifier)
    ] @name
    value: [
      (arrow_function body: (_) @body)
      (function_expression body: (_) @body)
    ]) @definition.method)

(interface_declaration
  name: (type_identifier) @name
  body: (interface_body) @body) @definition.interface

(interface_body
  (property_signature
    name: (property_identifier) @name) @definition.field)

(interface_body
  (method_signature
    name: (property_identifier) @name) @definition.method)

(type_alias_declaration
  name: (type_identifier) @name) @definition.type

(enum_declaration
  name: (identifier) @name
  body: (enum_body) @body) @definition.enum

(enum_body
  name: (property_identifier) @name @definition.constant)

(enum_body
  (enum_assignment
    name: (property_identifier) @name) @definition.constant)

(internal_module
  name: [
    (identifier)
    (nested_identifier)
  ] @name
  body: (statement_block) @body) @definition.module

(module
  name: [
    (identifier) @name
    (string) @name
  ]
  body: (statement_block)? @body) @definition.module

(program
  [
    (lexical_declaration (variable_declarator name: (identifier) @name) @definition.variable)
    (variable_declaration (variable_declarator name: (identifier) @name) @definition.variable)
    (export_statement
      declaration: [
        (lexical_declaration (variable_declarator name: (identifier) @name) @definition.variable)
        (variable_declaration (variable_declarator name: (identifier) @name) @definition.variable)
      ])
    (ambient_declaration
      (lexical_declaration (variable_declarator name: (identifier) @name) @definition.variable))
    (export_statement
      declaration: (ambient_declaration
        (lexical_declaration (variable_declarator name: (identifier) @name) @definition.variable)))
  ])

(program
  [
    (lexical_declaration "const" (variable_declarator name: (identifier) @name) @definition.constant)
    (export_statement
      declaration: (lexical_declaration "const" (variable_declarator name: (identifier) @name) @definition.constant))
    (ambient_declaration
      (lexical_declaration "const" (variable_declarator name: (identifier) @name) @definition.constant))
    (export_statement
      declaration: (ambient_declaration
        (lexical_declaration "const" (variable_declarator name: (identifier) @name) @definition.constant)))
  ])

(variable_declarator
  name: (identifier) @name
  value: [
    (arrow_function body: (_) @body)
    (function_expression body: (_) @body)
  ]) @definition.function

(variable_declarator
  name: (identifier)
  value: (object
    [
      (method_definition
        name: (property_identifier) @name
        body: (statement_block) @body) @definition.method
      (pair
        key: (property_identifier) @name
        value: [
          (arrow_function body: (_) @body)
          (function_expression body: (_) @body)
        ]) @definition.method
    ]))

(expression_statement
  (assignment_expression
    left: (member_expression
      property: (property_identifier) @name)
    right: [
      (arrow_function body: (_) @body)
      (function_expression body: (_) @body)
    ]) @definition.function)

(export_statement
  declaration: (_) @_export_decl)

(export_statement
  declaration: [
    (lexical_declaration (variable_declarator) @_export_decl)
    (ambient_declaration (_) @_export_decl)
  ])

(export_statement
  declaration: (ambient_declaration
    (lexical_declaration (variable_declarator) @_export_decl)))

(export_statement
  !source
  [
    (export_clause (export_specifier name: (identifier) @_export_name))
    (identifier) @_export_name
  ])

(import_statement
  source: (string) @import)

(export_statement
  source: (string) @import)

((call_expression
  function: (identifier) @_require
  arguments: (arguments . (string) @import .))
  (#eq? @_require "require"))

((call_expression
  function: [
    (identifier) @name
    (member_expression property: (property_identifier) @name)
  ]) @reference.call
  (#not-eq? @name "require"))

(new_expression
  constructor: [
    (identifier) @name
    (member_expression property: (property_identifier) @name)
  ]) @reference.class
