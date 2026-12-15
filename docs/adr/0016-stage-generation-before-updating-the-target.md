# Stage generation before updating the target

Render, format and validate in a temporary sibling directory before publishing a new project with a rename. Existing directories require a merge to preserve unrelated files and Git history. Preflight collisions, require explicit overwrite confirmation and keep rollback copies for changed files. A merge cannot promise the same atomic visibility as a new directory rename.

A dependency download failure after publication leaves the generated source intact and reports recovery steps.
