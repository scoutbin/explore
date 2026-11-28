; explore's symbol query for Rust. A definition that two patterns match keeps the one
; listed last, so the impl and trait forms below refine the general ones. A method's
; container is the type of its impl block, or its trait.

(function_item
  name: (identifier) @name
  body: (block) @body) @definition.function

(function_signature_item
  name: (identifier) @name) @definition.function

(const_item
  name: (identifier) @name) @definition.constant

(static_item
  name: (identifier) @name) @definition.constant

(type_item
  name: (type_identifier) @name) @definition.type

(impl_item
  type: [
    (type_identifier) @owner
    (generic_type type: (type_identifier) @owner)
    (scoped_type_identifier name: (type_identifier) @owner)
  ]
  body: (declaration_list
    [
      (function_item
        name: (identifier) @name
        body: (block) @body) @definition.method
      (const_item
        name: (identifier) @name) @definition.constant
      (type_item
        name: (type_identifier) @name) @definition.type
    ]))

(trait_item
  body: (declaration_list
    [
      (function_item
        name: (identifier) @name
        body: (block) @body) @definition.method
      (function_signature_item
        name: (identifier) @name) @definition.method
    ]))

(struct_item
  name: (type_identifier) @name
  body: (_)? @body) @definition.type

(union_item
  name: (type_identifier) @name
  body: (field_declaration_list) @body) @definition.type

(associated_type
  name: (type_identifier) @name) @definition.type

(enum_item
  name: (type_identifier) @name
  body: (enum_variant_list) @body) @definition.enum

(enum_variant_list
  (enum_variant
    name: (identifier) @name) @definition.constant)

(trait_item
  name: (type_identifier) @name
  body: (declaration_list) @body) @definition.interface

(mod_item
  name: (identifier) @name
  body: (declaration_list)? @body) @definition.module

(struct_item
  body: (field_declaration_list
    (field_declaration
      name: (field_identifier) @name) @definition.field))

(union_item
  body: (field_declaration_list
    (field_declaration
      name: (field_identifier) @name) @definition.field))

(macro_definition
  name: (identifier) @name) @definition.macro

(use_declaration
  argument: [
    (scoped_use_list path: (_) @import)
    (use_wildcard (_) @import)
    (use_as_clause path: (_) @import)
    (scoped_identifier) @import
    (identifier) @import
  ])

(extern_crate_declaration
  name: (identifier) @import)

(call_expression
  function: [
    (identifier) @name
    (scoped_identifier name: (identifier) @name)
    (field_expression field: (field_identifier) @name)
  ]) @reference.call

(macro_invocation
  macro: [
    (identifier) @name
    (scoped_identifier name: (identifier) @name)
  ]) @reference.call
