// canter-sandbox-image builds the prebuilt sandbox base image: a temporary
// 1x1 VM installs the headless package set, cleans itself for imaging, and
// powers off; it is then snapshotted and the build VM is deleted.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"time"

	"github.com/canter0/canter/internal/provider/compute"
	"github.com/canter0/canter/internal/wrencomputer"
)

func main() {
	if err := build(); err != nil {
		log.Fatal(err)
	}
}

func build() (err error) {
	base := flag.String("base-image", "", "verified Ubuntu 24.04 cloud image ID (e.g. Ubuntu Minimal); defaults to the provider Ubuntu 24.04 alias")
	version := flag.String("version", "1", "image build version stamped into /opt/canter/sandbox-image-version")
	flag.Parse()

	client, err := compute.NewFromEnv()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
	defer cancel()

	var shape compute.Shape
	var imageID string
	var networks []string
	if *base == "" {
		shape, imageID, networks, err = client.ResolveSize(ctx, 1, 1024, 10, "ubuntu-24.04")
	} else {
		shape, imageID, networks, err = client.ResolveSizePinned(ctx, 1, 1024, 10, *base)
	}
	if err != nil {
		return err
	}
	if shape.VCPU != 1 || shape.Memory != 1024 || shape.GB != 10 {
		return fmt.Errorf("build requires the 1x1x10 shape")
	}
	server, err := client.CreateManaged(ctx, compute.ManagedServerRequest{Name: "canter-sandbox-image-build", Sandbox: "canter-sandbox-image-build", FlavorID: shape.ID, ImageID: imageID, NetworkID: networks[0], UserData: wrencomputer.ImageBuildBootstrap(*version), ConfigDrive: *base != ""})
	if err != nil {
		return err
	}
	fmt.Println("build vm:", server.ID)
	defer func() {
		if err == nil {
			return
		}
		cleanup, stop := context.WithTimeout(context.Background(), 4*time.Minute)
		defer stop()
		for i := 0; i < 6; i++ {
			if e := client.Delete(cleanup, server.ID); e == nil || compute.IsNotFound(e) {
				if e = waitGone(cleanup, client, server.ID); e != nil {
					err = fmt.Errorf("%w; cleanup: %v", err, e)
				}
				return
			}
			time.Sleep(5 * time.Second)
		}
		err = fmt.Errorf("%w; failed to clean up build VM %s", err, server.ID)
	}()

	if _, err = client.WaitActive(ctx, server.ID); err != nil {
		return err
	}
	fmt.Println("vm active; waiting for bootstrap + poweroff")
	for {
		current, err := client.Server(ctx, server.ID)
		if err != nil {
			return err
		}
		if current.Status == "SHUTOFF" {
			break
		}
		if current.Status == "ERROR" {
			return fmt.Errorf("build vm entered ERROR")
		}
		time.Sleep(10 * time.Second)
	}

	name := fmt.Sprintf("canter-sandbox-%s-%d", time.Now().UTC().Format("20060102"), time.Now().Unix()%100000)
	image, err := client.CreateImage(ctx, server.ID, name, map[string]string{"canter.managed": "true", "canter.kind": "sandbox-image", "canter.image-version": *version})
	if err != nil {
		return err
	}
	fmt.Println("image:", image, name)
	for {
		status, err := client.ImageStatus(ctx, image)
		if err != nil {
			return err
		}
		if status == "active" {
			break
		}
		if status == "deleted" || status == "error" {
			return fmt.Errorf("image entered %s", status)
		}
		time.Sleep(10 * time.Second)
	}
	fmt.Println("image active:", image)
	if err := client.Delete(ctx, server.ID); err != nil {
		return err
	}
	if err := waitGone(ctx, client, server.ID); err != nil {
		return err
	}
	fmt.Println("build vm deleted")
	fmt.Printf("DONE set CANTER_SANDBOX_IMAGE=%s\n", image)
	return nil
}

// waitGone polls until the provider confirms the build VM is deleted.
func waitGone(ctx context.Context, client *compute.Client, id string) error {
	deadline := time.Now().Add(3 * time.Minute)
	for {
		_, err := client.Server(ctx, id)
		if compute.IsNotFound(err) {
			return nil
		}
		if err == nil {
			if time.Now().After(deadline) {
				return fmt.Errorf("build vm %s still exists after deletion", id)
			}
			time.Sleep(3 * time.Second)
			continue
		}
		return err
	}
}
