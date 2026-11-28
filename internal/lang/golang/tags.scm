; explore's symbol query for Go. A definition that two patterns match keeps the one
; listed last.

(function_declaration
  name: (identifier) @name
  body: (block)? @body) @definition.function

(method_declaration
  receiver: (parameter_list
    (parameter_declaration
      type: [
        (type_identifier) @owner
        (pointer_type (type_identifier) @owner)
        (generic_type type: (type_identifier) @owner)
        (pointer_type (generic_type type: (type_identifier) @owner))
      ]))
  name: (field_identifier) @name
  body: (block)? @body) @definition.method

(interface_type
  (method_elem name: (field_identifier) @name) @definition.method)

(source_file
  (type_declaration
    (type_spec name: (type_identifier) @name) @definition.type))

(source_file
  (type_declaration
    (type_alias name: (type_identifier) @name) @definition.type))

(source_file
  (type_declaration
    (type_spec
      name: (type_identifier) @name
      type: (struct_type) @body) @definition.type))

(source_file
  (type_declaration
    (type_spec
      name: (type_identifier) @name
      type: (interface_type) @body) @definition.interface))

(source_file
  (type_declaration
    (type_spec
      type: (struct_type
        (field_declaration_list
          (field_declaration name: (field_identifier) @name) @definition.field)))))

(source_file
  (type_declaration
    (type_spec
      type: (struct_type
        (field_declaration_list
          (field_declaration
            !name
            type: [
              (type_identifier) @name
              (qualified_type name: (type_identifier) @name)
              (generic_type type: (type_identifier) @name)
            ]) @definition.field)))))

(source_file
  (const_declaration
    (const_spec (identifier) @name) @definition.constant)
  (#not-eq? @name "_"))

(source_file
  (var_declaration
    [
      (var_spec (identifier) @name) @definition.variable
      (var_spec_list (var_spec (identifier) @name) @definition.variable)
    ])
  (#not-eq? @name "_"))

(import_spec
  path: [
    (interpreted_string_literal)
    (raw_string_literal)
  ] @import)

(call_expression
  function: [
    (identifier) @name
    (parenthesized_expression (identifier) @name)
    (selector_expression field: (field_identifier) @name)
    (parenthesized_expression (selector_expression field: (field_identifier) @name))
  ]) @reference.call
