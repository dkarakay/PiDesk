' Starts the PiDesk LLM helper in WSL, hidden, when you log in to Windows.
' Install: copy this file into  shell:startup  (Win+R → shell:startup).
CreateObject("WScript.Shell").Run "wsl.exe -d Ubuntu --exec bash -lc ""bash ~/dev/pi-desk/deploy/pc/pidesk-llm-helper.sh""", 0, False
