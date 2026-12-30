package main

// dialogProfile is how the controller answers a Windows window that asks something (see runDialogPad).
var dialogProfile = Profile{Name: "janela do Windows", Deadzone: 0.5, TriggerThreshold: 0.5,
	Buttons: map[string]string{"A": "ENTER", "B": "ESC", "DPAD_LEFT": "LEFT", "DPAD_RIGHT": "RIGHT", "DPAD_UP": "UP", "DPAD_DOWN": "DOWN"}}
