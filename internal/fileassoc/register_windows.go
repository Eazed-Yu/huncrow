package fileassoc

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"golang.org/x/sys/windows/registry"
)

func updateRegistration(add bool, data registration) error {
	if add {
		// Drop extensions an earlier release listed and this one does not.
		if err := deleteRegistrationKey(data.associations.path); err != nil {
			return fmt.Errorf("reset %s: %w", data.associations.path, err)
		}
		// Publish the application after all the capabilities exist.
		for _, group := range []registryValues{
			data.capabilities,
			data.associations,
			{RegisteredApplicationsKey, []registryValue{data.application}},
		} {
			if err := writeRegistryValues(group); err != nil {
				return fmt.Errorf("write %s: %w", group.path, err)
			}
		}
		return nil
	}
	if err := removeRegisteredApplication(data.application); err != nil {
		return fmt.Errorf("remove %s: %w", RegisteredApplicationsKey, err)
	}
	// FileAssociations is owned by this installer, including entries from
	// previous releases. DeleteKey removes its values but refuses subkeys.
	if err := deleteRegistrationKey(data.associations.path); err != nil {
		return fmt.Errorf("remove %s: %w", data.associations.path, err)
	}
	if err := removeCapabilities(data.capabilities); err != nil {
		return fmt.Errorf("remove %s: %w", data.capabilities.path, err)
	}
	return nil
}

func writeRegistryValues(group registryValues) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, group.path, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	for _, value := range group.values {
		if err := key.SetStringValue(value.name, value.data); err != nil {
			return fmt.Errorf("%s: %w", value.name, err)
		}
	}
	return nil
}

func removeRegisteredApplication(value registryValue) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, RegisteredApplicationsKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return missingRegistryEntry(err)
	}
	defer key.Close()
	path, kind, err := key.GetStringValue(value.name)
	if err != nil {
		return missingRegistryEntry(err)
	}
	if kind == registry.SZ && strings.EqualFold(path, value.data) {
		return missingRegistryEntry(key.DeleteValue(value.name))
	}
	return nil
}

func removeCapabilities(group registryValues) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, group.path, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return missingRegistryEntry(err)
	}
	defer key.Close()
	for _, value := range group.values {
		if err := missingRegistryEntry(key.DeleteValue(value.name)); err != nil {
			return fmt.Errorf("%s: %w", value.name, err)
		}
	}
	info, err := key.Stat()
	if err != nil {
		return err
	}
	if info.ValueCount == 0 && info.SubKeyCount == 0 {
		return deleteRegistrationKey(group.path)
	}
	return nil
}

func deleteRegistrationKey(path string) error {
	return missingRegistryEntry(registry.DeleteKey(registry.CURRENT_USER, path))
}

func missingRegistryEntry(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
