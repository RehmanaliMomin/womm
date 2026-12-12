# VHS demo: https://github.com/charmbracelet/vhs
# Regenerate with:  demo/setup.sh && vhs demo/womm.tape
Output docs/demo.gif

Set Shell "bash"
Set FontSize 14
Set Width 1280
Set Height 860
Set Padding 16
Set TypingSpeed 35ms
Set Theme "Dracula"

Hide
Type "export PATH=/tmp/womm-demo/bin:$PATH WOMM_AI=off PS1='\[\e[35m\]acme-web\[\e[0m\] $ ' && cd /tmp/womm-demo/acme-web && clear"
Enter
Show

Type "womm"
Sleep 300ms
Enter
Sleep 7s

Type "clear && womm init"
Sleep 300ms
Enter
Sleep 7s

Type "clear && womm doctor --no-services"
Sleep 300ms
Enter
Sleep 6s
