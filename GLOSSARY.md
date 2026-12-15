# kratos-craft

kratos-craft helps developers create a Go Kratos API from their chosen stack.

## Language

**Installer**:
The kratos-craft command-line tool that creates a project.
_Avoid_: Scaffolder, generator

**Wizard**:
The interactive questions the installer asks to collect project choices.

**Generated project**:
The standalone API project a developer owns after running the installer.
_Avoid_: Scaffold, output

**Combo**:
A supported combination of stack choices for a generated project.
_Avoid_: Preset, profile

**HTTP contract**:
The behavior HTTP clients can rely on across all combos and compatible create-nest-kit projects.

**Pattern**:
The way a generated project organizes business operations. Standard groups operations into use cases, while CQRS separates commands that change state from queries that read it.

**Layout**:
The way a generated project groups its code. Layer-first groups by responsibility and feature-first groups by business capability. Either layout can use either pattern.

**Database access option**:
The persistence implementation selected for a database. Together with the database, it determines which data access code a generated project contains.
_Avoid_: ORM choice

## Identity and access

**Session**:
One successful login and the tokens associated with it. A session can span HTTP and gRPC and can be revoked independently of other logins.

**Operation policy**:
An operation's declared access requirement. It permits public access, requires a signed-in user, or requires specific permissions.

**Permission**:
A named capability defined by the application.

**Role**:
A named set of permissions assigned to users. System roles have restrictions on renaming and deletion.

**Effective permissions**:
The union of permissions granted by a user's current roles.

## Background delivery

**Outbox**:
The durable record of pending work saved together with the business change that requires it.

**Dispatcher**:
The part of the application that forwards pending outbox entries to the job queue.

**Worker**:
The part of the application that processes queued jobs, including sending transactional mail.

## Project generation

**Preset**:
A reusable set of installer answers that can be applied to several projects.

**Layer**:
A group of project files and settings contributed together by the base kit or a selected option.

**Manifest**:
The description of what a layer contributes to a generated project.

**Generation plan**:
The resolved set of files, destinations and setup actions for a single installer run.

**Relocation**:
The mapping of shared source files into the chosen project layout.
