# Keep the installer and generated projects independent

We will distribute kratos-craft as a standalone Go executable with embedded templates, a wizard and non-interactive flags so developers can use it without Node.js. Generated projects follow Go and Kratos conventions and require neither a kratos-craft runtime nor future regeneration. Developers own the generated code and decide how to adopt later kit changes.
