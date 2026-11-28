; explore's symbol query for C#. A definition that two patterns match keeps the one
; listed last, so the const refinement follows the field pattern. The members of a
; file-scoped namespace do not have it as container: the grammar ends that node at its
; declaration line.

(namespace_declaration
  name: [
    (identifier)
    (qualified_name)
  ] @name
  body: (declaration_list) @body) @definition.module

(file_scoped_namespace_declaration
  name: [
    (identifier)
    (qualified_name)
  ] @name) @definition.module

(class_declaration
  name: (identifier) @name
  body: (declaration_list) @body) @definition.class

(record_declaration
  name: (identifier) @name
  body: (declaration_list)? @body) @definition.class

(record_declaration
  (parameter_list
    (parameter
      name: (identifier) @name @body) @definition.field))

(struct_declaration
  name: (identifier) @name
  body: (declaration_list) @body) @definition.type

(delegate_declaration
  name: (identifier) @name) @definition.type

(interface_declaration
  name: (identifier) @name
  body: (declaration_list) @body) @definition.interface

(enum_declaration
  name: (identifier) @name
  body: (enum_member_declaration_list) @body) @definition.enum

(enum_member_declaration
  name: (identifier) @name) @definition.constant

(method_declaration
  name: (identifier) @name
  body: [
    (block)
    (arrow_expression_clause)
  ]? @body) @definition.method

(constructor_declaration
  name: (identifier) @name
  body: [
    (block)
    (arrow_expression_clause)
  ]? @body) @definition.method

(local_function_statement
  name: (identifier) @name
  body: [
    (block)
    (arrow_expression_clause)
  ] @body) @definition.function

(property_declaration
  name: (identifier) @name) @definition.field

(field_declaration
  (variable_declaration
    (variable_declarator
      name: (identifier) @name))) @definition.field

((field_declaration
  (modifier) @_const
  (variable_declaration
    (variable_declarator
      name: (identifier) @name))) @definition.constant
  (#eq? @_const "const"))

(event_field_declaration
  (variable_declaration
    (variable_declarator
      name: (identifier) @name))) @definition.field

(event_declaration
  name: (identifier) @name) @definition.field

(using_directive
  !name
  [
    (identifier)
    (qualified_name)
  ] @import)

(using_directive
  name: (identifier)
  .
  [
    (identifier)
    (qualified_name)
  ] @import)

(invocation_expression
  function: [
    (identifier) @name
    (generic_name (identifier) @name)
    (member_access_expression name: (identifier) @name)
    (member_access_expression name: (generic_name (identifier) @name))
  ]) @reference.call

(object_creation_expression
  type: [
    (identifier) @name
    (generic_name (identifier) @name)
    (qualified_name name: (identifier) @name)
  ]) @reference.class
