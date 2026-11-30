# Render from the repository root with: vhs docs/tapes/setup.tape
Output docs/assets/setup.gif

Set Shell "bash"
Set FontFamily "JetBrains Mono"
Set FontSize 15
Set Width 1100
Set Height 600
Set Padding 28
Set TypingSpeed 45ms
Set Theme {"name":"gatewatch","black":"#0f1112","red":"#ef4444","green":"#22c55e","yellow":"#f59e0b","blue":"#58a6ff","magenta":"#8b5cf6","cyan":"#58a6ff","white":"#a7aeb1","brightBlack":"#5a6164","brightRed":"#ef4444","brightGreen":"#22c55e","brightYellow":"#f59e0b","brightBlue":"#58a6ff","brightMagenta":"#8b5cf6","brightCyan":"#58a6ff","brightWhite":"#fefefe","background":"#0f1112","foreground":"#fefefe","selection":"#343839","cursor":"#58a6ff"}

Hide
Type "go build -o /tmp/gatewatch-demo ./cmd/gatewatch && sudo() { /tmp/gatewatch-demo setup --demo; }; export PS1='$ '; clear"
Enter
Sleep 8s
Show

Type "sudo gatewatch setup"
Sleep 500ms
Enter
Sleep 2s
Enter
Sleep 4s
Enter
Sleep 1.5s
Enter
Sleep 3s
Type "xoxb-7319-5512-demo"
Sleep 500ms
Enter
Sleep 1.5s
Type "C0123456789"
Sleep 500ms
Enter
Sleep 3.5s
Enter
Sleep 2.5s
Enter
Sleep 2s
Enter
Sleep 2s
Enter
Sleep 2.5s
Enter
Sleep 5s
Enter
Sleep 4s
